package record

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/jcs"
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

const zeroDigest = "0000000000000000000000000000000000000000000000000000000000000000"

type entry struct {
	Run     string          `json:"run"`
	Seq     int             `json:"seq"`
	Prev    string          `json:"prev"`
	Kind    string          `json:"kind"`
	Source  string          `json:"source"`
	Ordinal int             `json:"ordinal"`
	At      time.Time       `json:"at"`
	Payload json.RawMessage `json:"payload"`
	SHA256  string          `json:"sha256,omitempty"`
}

type Ledger struct {
	Head          string
	Entries       int
	Summary       Summary
	Served        []Served
	Refs          map[string]Ref
	FinalSnapshot *Ref
}

type producerState struct {
	source        string
	last          int
	starts, stops int
}

// ledgerState reconciles independent producer stop receipts, open requests and
// snapshot slot attempts with the events the chain writer actually received.
type ledgerState struct {
	Ledger
	run       string
	bounds    Boundaries
	producers map[string]producerState
	open      map[string]requestObservation
	ids       map[string]bool
	models    map[string]int
	reasons   map[string]bool
	slots     map[string]Snapshot
}

type requestObservation struct {
	source string
	at     time.Time
}

func newLedger(run string) *ledgerState {
	return &ledgerState{
		Ledger: Ledger{Head: zeroDigest, Refs: map[string]Ref{}, Served: []Served{}, Summary: Summary{
			Producers: map[string]SourceCount{"relay": {}, "snapshot": {}}, Coverage: Coverage{Traffic: true, Attribution: true, Snapshots: true, Reasons: []string{}},
		}},
		run: run, producers: make(map[string]producerState), open: make(map[string]requestObservation),
		ids: make(map[string]bool), models: make(map[string]int), reasons: make(map[string]bool), slots: make(map[string]Snapshot),
	}
}

func (s *ledgerState) gap(reason string) {
	s.reasons[reason] = true
	s.Summary.Coverage.Traffic = false
}

func (s *ledgerState) addRef(ref *Ref, group, suffix string) error {
	if ref == nil {
		return nil
	}
	if ref.Bytes < 0 || !digestPattern.MatchString(ref.SHA256) || ref.Path != blobPath(group, suffix, ref.SHA256) {
		return errors.New("invalid chain blob reference")
	}
	if prev, ok := s.Refs[ref.Path]; ok && prev != *ref {
		return errors.New("ambiguous chain blob reference")
	}
	s.Refs[ref.Path] = *ref
	return nil
}

func phase(at time.Time, b Boundaries) string {
	if !b.TEnd.IsZero() && at.After(b.TEnd) {
		return "teardown"
	}
	if (!b.PrepareEnd.IsZero() && !at.After(b.PrepareEnd)) || b.T0.IsZero() || at.Before(b.T0) {
		return "prepare"
	}
	return "timed"
}

func (s *ledgerState) accept(e entry) error {
	group, _, _ := strings.Cut(e.Source, "-")
	if group != "relay" && group != "snapshot" {
		return errors.New("invalid chain producer")
	}
	producer := s.producers[e.Source]
	producer.source = group
	count := s.Summary.Producers[group]
	if producer.last+1 != e.Ordinal || producer.stops > 0 {
		s.gap(group + "_producer_ordinal_or_marker")
		count.Losses++
	}
	producer.last = e.Ordinal
	count.Events++
	switch e.Kind {
	case "producer_start":
		producer.starts++
		count.Starts++
		if count.Starts > 1 || e.Ordinal != 1 || string(e.Payload) != "{}" {
			s.gap(group + "_producer_restart_or_bad_start")
		}
	case "producer_stop":
		producer.stops++
		count.Stops++
		var end ProducerEnd
		if err := decode(e.Payload, &end); err != nil || end.Events < 1 || end.Losses < 0 {
			return errors.New("invalid producer stop receipt")
		}
		if end.Events != e.Ordinal-1 || count.Events != end.Events+1 && count.Starts == 1 {
			s.gap(group + "_producer_count_mismatch")
		}
		count.Losses += end.Losses
		if end.Losses > 0 {
			s.gap(group + "_producer_reported_loss")
		}
	case "producer_read_gap":
		count.Losses++
		s.gap(group + "_producer_journal_unreadable")
	case "capture_gap":
		var reason string
		if group != "relay" || decode(e.Payload, &reason) != nil || !gapCode.MatchString(reason) {
			return errors.New("invalid relay gap")
		}
		s.gap(reason)
		count.Losses++
	case "request_open":
		var q RequestOpen
		if group != "relay" || decode(e.Payload, &q) != nil || q.Connection < 1 || q.Ordinal < 1 ||
			q.ID != fmt.Sprintf("%s/%s/%d/%d", s.run, e.Source, q.Connection, q.Ordinal) {
			return errors.New("invalid request open")
		}
		if s.ids[q.ID] {
			return errors.New("duplicate request ID")
		}
		s.ids[q.ID] = true
		s.open[q.ID] = requestObservation{e.Source, e.At}
	case "request_terminal":
		var q Terminal
		if group != "relay" || decode(e.Payload, &q) != nil || q.ID == "" || !q.End.Equal(e.At) ||
			q.Start.After(q.End) || q.Phase != phase(q.Start, s.bounds) || !validCompletion(q.Completion) ||
			strings.ContainsAny(q.Path, "?#") || q.Path != "" && !strings.HasPrefix(q.Path, "/") {
			return errors.New("invalid request terminal")
		}
		if o, ok := s.open[q.ID]; !ok || o.source != e.Source || !o.at.Equal(q.Start) {
			s.gap("unmatched_request_terminal")
		}
		delete(s.open, q.ID)
		s.Summary.ClosedRequests++
		if q.Request == nil || q.Response == nil {
			s.gap("missing_body_reference")
		}
		for _, ref := range []*Ref{q.Request, q.Response} {
			if err := s.addRef(ref, "bodies", ""); err != nil {
				return err
			}
		}
		if q.ModelAnswer {
			if q.Model == "" || q.Source == "" {
				if q.Missing == "" {
					return errors.New("model answer lacks an attribution reason")
				}
				s.Summary.Coverage.Attribution = false
				s.reasons["unattributed_model_answer"] = true
			} else {
				if q.Source != "relay response" || q.Missing != "" {
					return errors.New("invalid model answer source")
				}
				s.models[q.Model]++
			}
		} else if q.Model != "" || q.Source != "" || q.Missing != "" {
			return errors.New("attribution on a non-model response")
		}
	case "snapshot":
		var shot Snapshot
		if group != "snapshot" || decode(e.Payload, &shot) != nil || shot.Slot == "" ||
			shot.Scheduled.IsZero() || shot.Observed.UTC.IsZero() || !shot.Observed.UTC.Equal(e.At) ||
			(shot.Archive == nil) == (shot.Miss == "") {
			return errors.New("invalid snapshot attempt")
		}
		if _, duplicate := s.slots[shot.Slot]; duplicate {
			return errors.New("duplicate snapshot slot")
		}
		if err := s.addRef(shot.Archive, "snapshots", ".tar.zst"); err != nil {
			return err
		}
		s.slots[shot.Slot] = shot
		s.Summary.SnapshotAttempts++
		if shot.Archive == nil {
			s.Summary.Coverage.Snapshots = false
			s.Summary.SnapshotMisses++
		}
	default:
		return errors.New("unsupported chain entry kind")
	}
	s.Summary.Producers[group] = count
	s.producers[e.Source] = producer
	return nil
}

var gapCode = regexp.MustCompile(`^[a-z_]{1,80}$`)

func validCompletion(how string) bool {
	switch how {
	case "complete", "up-eof", "down-eof", "client-error", "server-error", "relay-shutdown", "pump-failed", "null-health", "unknown":
		return true
	}
	return false
}

func (s *ledgerState) reconcile() {
	s.FinalSnapshot = s.slots["final"].Archive
	for _, group := range []string{"relay", "snapshot"} {
		n := s.Summary.Producers[group]
		if n.Starts != 1 || n.Stops != 1 {
			s.gap(group + "_producer_markers_missing_or_ambiguous")
		}
	}
	for _, p := range s.producers {
		if p.starts != 1 || p.stops != 1 {
			s.gap(p.source + "_producer_unclosed")
		}
	}
	if len(s.open) > 0 {
		s.gap("unmatched_request_open")
	}
	b := s.bounds
	if b.RelayRestarted {
		s.gap("runner_observed_relay_restart")
	}
	deliveryAt, endAt := b.Delivery.UTC, b.TEnd
	if deliveryAt.IsZero() || endAt.IsZero() || b.PrepareEnd.IsZero() {
		s.Summary.Coverage.Snapshots = false
		s.gap("run_boundaries_missing")
	} else {
		s.checkSlot("baseline", deliveryAt)
		if !b.T0.IsZero() {
			for i, at := 1, b.T0.Add(Cadence); at.Before(endAt); i, at = i+1, at.Add(Cadence) {
				s.checkSlot(strconv.Itoa(i), at)
			}
		}
		s.checkSlot("final", endAt)
		if len(s.slots) != 2+slotCount(b.T0, endAt) {
			s.Summary.Coverage.Snapshots = false
			s.gap("snapshot_schedule_mismatch")
		}
	}
	for model, requests := range s.models {
		s.Served = append(s.Served, Served{model, requests, "relay response"})
	}
	sort.Slice(s.Served, func(i, j int) bool { return s.Served[i].Model < s.Served[j].Model })
	for reason := range s.reasons {
		s.Summary.Coverage.Reasons = append(s.Summary.Coverage.Reasons, reason)
	}
	sort.Strings(s.Summary.Coverage.Reasons)
}

func (s *ledgerState) checkSlot(id string, at time.Time) {
	shot, exists := s.slots[id]
	if !exists || !shot.Scheduled.Equal(at) {
		s.Summary.Coverage.Snapshots = false
		s.gap("snapshot_schedule_mismatch")
	}
}

func slotCount(t0, end time.Time) int {
	if t0.IsZero() || !end.After(t0) {
		return 0
	}
	return int((end.Sub(t0) - time.Nanosecond) / Cadence)
}

func decode(raw []byte, dest any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dest); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing JSON content")
	}
	return nil
}

func canonical(value any) ([]byte, error) {
	v, err := jcs.Normalize(value)
	if err != nil {
		return nil, err
	}
	return jcs.Canonicalize(v)
}

func appendEntry(w io.Writer, s *ledgerState, e entry) error {
	e.Run, e.Seq, e.Prev = s.run, s.Entries, s.Head
	raw, err := canonical(e)
	if err != nil {
		return err
	}
	e.SHA256, _, _ = hashReader(bytes.NewReader(raw))
	raw, err = canonical(e)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(raw, '\n')); err != nil {
		return err
	}
	s.Head, s.Entries = e.SHA256, s.Entries+1
	return nil
}

// Finalize serializes the durable producer outboxes to one immutable chain.
// Interrupted drafts can be retried. An already published chain is read back.
func Finalize(dir, run string, b Boundaries, start time.Time) (Ledger, error) {
	lock, err := os.OpenFile(filepath.Join(dir, Directory, ".chain.lock.tmp"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return Ledger{}, err
	}
	defer lock.Close()
	if err := flock(lock); err != nil {
		return Ledger{}, err
	}
	dest := filepath.Join(dir, Chain)
	if f, err := os.Open(dest); err == nil {
		defer f.Close()
		return ReadChain(f, run)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Ledger{}, err
	}
	f, err := os.CreateTemp(filepath.Join(dir, Directory), ".chain-*.tmp")
	if err != nil {
		return Ledger{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	s := newLedger(run)
	s.bounds = b
	startPayload, err := json.Marshal(b)
	if err != nil {
		return Ledger{}, err
	}
	if err := appendEntry(f, s, entry{Kind: "start", Source: "writer", Ordinal: 1, At: start.UTC(), Payload: startPayload}); err != nil {
		return Ledger{}, err
	}
	paths, err := filepath.Glob(filepath.Join(dir, Directory, "*-*.jsonl"))
	if err != nil {
		return Ledger{}, err
	}
	for _, p := range paths {
		source := filepath.Base(p)
		if !strings.HasPrefix(source, "relay-") && !strings.HasPrefix(source, "snapshot-") {
			continue
		}
		if err := drain(f, s, p, source, start); err != nil {
			return Ledger{}, err
		}
	}
	s.reconcile()
	raw, err := json.Marshal(s.Summary)
	if err != nil {
		return Ledger{}, err
	}
	if err := appendEntry(f, s, entry{Kind: "close", Source: "writer", Ordinal: 2, At: time.Now().UTC(), Payload: raw}); err != nil {
		return Ledger{}, err
	}
	if err := f.Sync(); err != nil {
		return Ledger{}, err
	}
	if err := os.Link(f.Name(), dest); err != nil {
		return Ledger{}, err
	}
	return s.Ledger, syncDir(filepath.Dir(dest))
}

func drain(dst io.Writer, s *ledgerState, path, source string, start time.Time) error {
	p, err := os.Open(path)
	if err != nil {
		return err
	}
	defer p.Close()
	var writeErr error
	err = scanLines(p, func(raw []byte) error {
		var e Event
		if decode(raw, &e) != nil || e.Ordinal < 1 || e.At.IsZero() || len(e.Payload) == 0 {
			return errors.New("malformed producer event")
		}
		if e.Kind == "request_terminal" {
			var q Terminal
			if err := decode(e.Payload, &q); err != nil {
				return err
			}
			q.Phase = phase(q.Start, s.bounds)
			raw, err := json.Marshal(q)
			if err != nil {
				return err
			}
			e.Payload = raw
		}
		line := entry{Kind: e.Kind, Source: source, Ordinal: e.Ordinal, At: e.At, Payload: e.Payload}
		if err := s.accept(line); err != nil {
			return err
		}
		writeErr = appendEntry(dst, s, line)
		return writeErr
	})
	if writeErr != nil {
		return writeErr
	}
	if err != nil {
		line := entry{Kind: "producer_read_gap", Source: source, Ordinal: s.producers[source].last + 1, At: start.UTC(), Payload: json.RawMessage("{}")}
		if err := s.accept(line); err != nil {
			return err
		}
		return appendEntry(dst, s, line)
	}
	return nil
}

// ReadChain checks structure, RFC 8785 hashes, request pairing and coverage.
// It returns references for the caller to check against the signed manifest.
func ReadChain(r io.Reader, run string) (Ledger, error) {
	s := newLedger(run)
	closed := false
	err := scanLines(r, func(raw []byte) error {
		if closed {
			return errors.New("entries after chain close")
		}
		var e entry
		if decode(raw, &e) != nil || e.Run != run || e.Seq != s.Entries || e.Prev != s.Head ||
			e.At.IsZero() || e.Ordinal < 1 || !digestPattern.MatchString(e.SHA256) {
			return fmt.Errorf("invalid chain link at sequence %d", s.Entries)
		}
		actual, err := jcs.CanonicalizeJSON(raw)
		if err != nil || !bytes.Equal(actual, raw) {
			return fmt.Errorf("non-canonical chain line at sequence %d", s.Entries)
		}
		hash := e.SHA256
		e.SHA256 = ""
		unsigned, err := canonical(e)
		calculated, _, _ := hashReader(bytes.NewReader(unsigned))
		if err != nil || calculated != hash {
			return fmt.Errorf("chain hash mismatch at sequence %d", s.Entries)
		}
		switch {
		case s.Entries == 0:
			if e.Kind != "start" || e.Source != "writer" || e.Ordinal != 1 || decode(e.Payload, &s.bounds) != nil {
				return errors.New("invalid chain start")
			}
		case e.Kind == "close":
			var summary Summary
			s.reconcile()
			if e.Source != "writer" || e.Ordinal != 2 || decode(e.Payload, &summary) != nil || !reflect.DeepEqual(summary, s.Summary) {
				return errors.New("chain producer counts or coverage do not reconcile")
			}
			closed = true
		default:
			if err := s.accept(e); err != nil {
				return err
			}
		}
		s.Head, s.Entries = hash, s.Entries+1
		return nil
	})
	if err == nil && !closed {
		err = errors.New("chain close missing")
	}
	return s.Ledger, err
}
