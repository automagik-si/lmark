package judge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/scrub"
)

const (
	rawResponses   = "judge/responses"
	attemptResults = "judge/attempt-results"
)

// Tokens are disjoint billed classes in the synthetic local tariff.
type Tokens struct {
	Input      int64 `json:"input"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
	Output     int64 `json:"output"`
	Reasoning  int64 `json:"reasoning"`
}

type Allowance struct {
	NanoUSD int64 `json:"nanousd"`
	Tokens  int64 `json:"tokens"`
}

func (a Allowance) valid() bool {
	const maxExact = 1<<53 - 1
	return a.NanoUSD >= 0 && a.NanoUSD <= maxExact && a.Tokens >= 0 && a.Tokens <= maxExact
}

func (t Tokens) within(limit Tokens) bool {
	return t.Input >= 0 && t.Input <= limit.Input && t.Output >= 0 && t.Output <= limit.Output &&
		t.CacheRead >= 0 && t.CacheRead <= limit.CacheRead && t.CacheWrite >= 0 && t.CacheWrite <= limit.CacheWrite &&
		t.Reasoning >= 0 && t.Reasoning <= limit.Reasoning
}

func charge(usage, tariff Tokens) Allowance {
	return Allowance{NanoUSD: usage.Input*tariff.Input + usage.CacheRead*tariff.CacheRead + usage.CacheWrite*tariff.CacheWrite +
		usage.Output*tariff.Output + usage.Reasoning*tariff.Reasoning,
		Tokens: usage.Input + usage.CacheRead + usage.CacheWrite + usage.Output + usage.Reasoning}
}

type attemptStart struct {
	Manifest   string     `json:"manifest"`
	Package    string     `json:"blind_package"`
	Order      string     `json:"order"`
	Request    orderPin   `json:"request"`
	Assignment assignment `json:"assignment"`
	Number     int        `json:"attempt"`
	Previous   string     `json:"previous_attempt,omitempty"`
	Limit      Tokens     `json:"reserved_token_limits"`
	Tariff     Tokens     `json:"simulated_nanousd_per_token"`
	Reserve    Allowance  `json:"reserved"`
}

type attemptEnd struct {
	Served    *Pin            `json:"served,omitempty"`
	Raw       string          `json:"raw_response_sha256,omitempty"`
	Usage     *Tokens         `json:"usage,omitempty"`
	Cost      *Allowance      `json:"simulated_cost,omitempty"`
	Parsed    *Response       `json:"parsed,omitempty"`
	Checks    []EvidenceCheck `json:"citation_checks,omitempty"`
	Failure   string          `json:"pending_reason,omitempty"`
	Transient bool            `json:"transient,omitempty"`
}

type attempt struct {
	ID             string          `json:"id"`
	Start          attemptStart    `json:"start"`
	Result         string          `json:"result_digest,omitempty"`
	End            *attemptEnd     `json:"result,omitempty"`
	Reconciliation *Reconciliation `json:"billing_reconciliation,omitempty"`
}

type Reconciliation struct {
	Attempt string `json:"attempt_id"`
	Usage   Tokens `json:"usage"`
	Receipt string `json:"billing_receipt_sha256"`
}

type ledger struct {
	store    *probe.Store
	manifest string
	calls    map[string]attempt
	byPair   map[string][]attempt
	handoff  map[string]string
	spent    Allowance
	unknown  int
}

func (r Runner) loadManifest(id string) (manifest, error) {
	var m manifest
	if err := readObject(r.Blind.Store, manifestGroup, id, &m); err != nil {
		return m, err
	}
	if m.Version != Version || m.Eligibility != Eligibility || m.Task != Task || m.View != blind.View {
		return m, errors.New("judge manifest version or eligibility does not match")
	}
	return m, nil
}

func readObject(store *probe.Store, group, id string, out any) error {
	if !probe.IsDigest(id) {
		return errors.New("invalid private judge object digest")
	}
	data, err := scrub.ReadPinned(store.Root, group+"/"+strings.TrimPrefix(id, "sha256:"), id, 16<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (r Runner) lock(ctx context.Context, id string) (func(), error) {
	if !probe.IsDigest(id) {
		return nil, errors.New("invalid judge manifest digest")
	}
	store := r.Blind.Store
	if err := store.MkdirAll("judge/locks", 0o700); err != nil {
		return nil, err
	}
	f, err := store.OpenFile("judge/locks/"+strings.TrimPrefix(id, "sha256:"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
	if err = errors.Join(err, ctx.Err()); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func recordPath(manifest, id, kind string) string {
	return filepath.Join("judge/ledger", strings.TrimPrefix(manifest, "sha256:"), strings.TrimPrefix(id, "sha256:")+"."+kind+".json")
}

func (l *ledger) put(id, kind string, value any) error {
	raw, err := jcs.Canonicalize(value)
	if err != nil {
		return err
	}
	return probe.Write(l.store.Root, recordPath(l.manifest, id, kind), raw, true)
}

func (l *ledger) read(id, kind string, value any) (bool, error) {
	err := scrub.ReadPrivateJSON(l.store.Root, recordPath(l.manifest, id, kind), value)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func callSpec(manifest string, pair frozenPair, a assignment, order string, n int, prev string) attemptStart {
	pin := pair.Orders[order]
	limit := Tokens{Input: int64(pin.Size), Output: int64(panel.Settings.MaxOutputTokens)}
	return attemptStart{manifest, pair.Package, order, pin, a, n, prev, limit, panel.Tariff, charge(limit, panel.Tariff)}
}

func loadLedger(store *probe.Store, id string, m manifest) (*ledger, error) {
	l := &ledger{store: store, manifest: id, calls: map[string]attempt{}, byPair: map[string][]attempt{}, handoff: map[string]string{}}
	for _, pair := range m.Pairs {
		for _, a := range pair.Assignments {
			for _, order := range orders {
				previous := ""
				for n := 1; n <= 2; n++ {
					spec := callSpec(id, pair, a, order, n, previous)
					entry, exists, err := l.readAttempt(spec)
					if err != nil {
						return nil, err
					}
					if !exists {
						break
					}
					l.add(entry)
					previous = entry.ID
				}
			}
		}
	}
	return l, nil
}

func (l *ledger) readAttempt(spec attemptStart) (attempt, bool, error) {
	var entry attempt
	id, err := jcs.SHA256Key(spec)
	if err != nil {
		return entry, false, err
	}
	ok, err := l.read(id, "reserved", &entry.Start)
	if !ok || err != nil {
		return entry, false, err
	}
	entry.ID = id
	if entry.Start != spec {
		return entry, false, errors.New("judge reservation differs from the frozen call")
	}
	var end attemptEnd
	if ok, err := l.read(id, "result", &entry.Result); err != nil {
		return entry, false, err
	} else if ok {
		if err := readObject(l.store, attemptResults, entry.Result, &end); err != nil {
			return entry, false, err
		}
		if end.Usage != nil && (!end.Usage.within(spec.Limit) || end.Cost == nil || *end.Cost != charge(*end.Usage, spec.Tariff)) || end.Usage == nil && end.Cost != nil {
			return entry, false, errors.New("judge attempt's billing record is inconsistent")
		}
		entry.End = &end
	}
	var receipt Reconciliation
	if ok, err := l.read(id, "reconciled", &receipt); err != nil {
		return entry, false, err
	} else if ok {
		if receipt.Attempt != id || !receipt.Usage.within(spec.Limit) || !probe.IsDigest(receipt.Receipt) || entry.End != nil && entry.End.Cost != nil {
			return entry, false, errors.New("invalid judge billing reconciliation")
		}
		if _, err := scrub.ReadPinned(l.store.Root, "judge/billing-receipts/"+strings.TrimPrefix(receipt.Receipt, "sha256:"), receipt.Receipt, 1<<20); err != nil {
			return entry, false, errors.New("private simulated billing receipt unavailable")
		}
		entry.Reconciliation = &receipt
	}
	return entry, true, nil
}

func (a attempt) cost() *Allowance {
	if a.End != nil && a.End.Cost != nil {
		return a.End.Cost
	}
	if a.Reconciliation == nil {
		return nil
	}
	cost := charge(a.Reconciliation.Usage, a.Start.Tariff)
	return &cost
}

func (a attempt) retryable() bool {
	return a.cost() != nil && (a.End == nil || a.End.Transient)
}

func (l *ledger) add(a attempt) {
	l.calls[a.ID] = a
	l.byPair[a.Start.Package] = append(l.byPair[a.Start.Package], a)
	if cost := a.cost(); cost != nil {
		l.spent.NanoUSD += cost.NanoUSD
		l.spent.Tokens += cost.Tokens
	} else {
		l.unknown++
	}
}

func (l *ledger) records() []attempt {
	return slices.SortedFunc(maps.Values(l.calls), func(a, b attempt) int { return strings.Compare(a.ID, b.ID) })
}

func (l *ledger) canCall(limit Allowance, spec attemptStart) string {
	if l.unknown != 0 {
		return "unknown billing requires reconciliation"
	}
	if spec.Limit.Input > panel.MaxInput {
		return "local judge input token limit reached"
	}
	if spec.Reserve.NanoUSD > limit.NanoUSD-l.spent.NanoUSD || spec.Reserve.Tokens > limit.Tokens-l.spent.Tokens {
		return "simulated judge allowance exhausted"
	}
	return ""
}

func (l *ledger) call(ctx context.Context, spec attemptStart, id string, o blind.CheckedOrder, bindings [2]blind.PairSide) error {
	p, err := providerFor(spec.Assignment.Seat.Double)
	if err != nil {
		return err
	}
	return o.Handoff(ctx, func(body []byte) error {
		if err := checkBytes(body, spec.Request.Body); err != nil {
			return err
		}
		if err := l.put(id, "reserved", spec); err != nil {
			return err
		}
		callCtx, cancel := context.WithTimeout(ctx, time.Duration(panel.DeadlineMS)*time.Millisecond)
		defer cancel()
		d := p.Call(callCtx, spec.Assignment.Seat.Pin, body, spec.Number)
		end := attemptEnd{Served: d.Served, Failure: d.Failure, Transient: d.Transient}
		if len(d.Raw) > 0 && len(d.Raw) <= maxResponse {
			end.Raw, err = l.store.PutBytes(rawResponses, d.Raw)
			if err != nil {
				return err
			}
		}
		switch {
		case d.Usage == nil || !d.Usage.within(spec.Limit):
			end.Failure = "unknown billing requires reconciliation"
		default:
			end.Usage = d.Usage
			cost := charge(*d.Usage, spec.Tariff)
			end.Cost = &cost
		}
		if end.Failure == "" {
			if d.Served == nil || *d.Served != spec.Assignment.Seat.Pin {
				end.Failure = "served judge model does not match the frozen pin"
			} else if parsed, err := decodeResponse(d.Raw); err != nil {
				end.Failure = err.Error()
			} else {
				end.Parsed = &parsed
				end.Checks, end.Failure = checkResponse(parsed, o, bindings)
			}
		}
		result, err := l.store.Put(attemptResults, end)
		if err != nil {
			return err
		}
		if err := l.put(id, "result", result); err != nil {
			return err
		}
		l.add(attempt{ID: id, Start: spec, Result: result, End: &end})
		return nil
	})
}

func (r Runner) Reconcile(ctx context.Context, manifestID string, reconciliation Reconciliation, receipt []byte) error {
	if !probe.IsDigest(reconciliation.Attempt) || len(receipt) == 0 || len(receipt) > 1<<20 || probe.Digest(receipt) != reconciliation.Receipt {
		return errors.New("reconciliation requires a pinned private local billing receipt")
	}
	m, err := r.loadManifest(manifestID)
	if err != nil {
		return err
	}
	unlock, err := r.lock(ctx, manifestID)
	if err != nil {
		return err
	}
	defer unlock()
	l, err := loadLedger(r.Blind.Store, manifestID, m)
	if err != nil {
		return err
	}
	a, ok := l.calls[reconciliation.Attempt]
	if !ok || !reconciliation.Usage.within(a.Start.Limit) {
		return errors.New("billing reconciliation does not match a frozen attempt and its reservation")
	}
	if a.Reconciliation != nil && *a.Reconciliation == reconciliation {
		return nil
	}
	if a.cost() != nil {
		return errors.New("attempt billing is already known")
	}
	if _, err := l.store.PutBytes("judge/billing-receipts", receipt); err != nil {
		return fmt.Errorf("retain local billing receipt: %w", err)
	}
	return l.put(a.ID, "reconciled", reconciliation)
}
