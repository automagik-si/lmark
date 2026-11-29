package arena

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/scrub"
)

type engine struct {
	mu         sync.Mutex
	batch      batch
	ledger     *ledger
	now        func() time.Time
	random     func(int) int
	identities []identity
	entries    []event
	sessions   map[string]*session
	current    map[string]string
	draws      map[string]*assignment
	timing     map[string]*observation
	debits     []debit
	cuts       []Cut
	clock      time.Time
	retired    bool
	changed    chan struct{}
}

type frozen struct {
	Opened, Close time.Time
	Media         bool
	Pin           string
	Scan          scrub.Report
}

// Init freezes a single private synthetic batch and writes the local credentials.
func Init(dir string, closes time.Time, syntheticMedia bool) error {
	if !closes.After(time.Now()) {
		return errors.New("arena closing time must be in the future")
	}
	l, err := openLedger(dir)
	if err != nil {
		return err
	}
	defer l.close()
	if _, err := l.root.Stat("batch.json"); !errors.Is(err, os.ErrNotExist) {
		return errors.New("arena directory is already initialized or unavailable")
	}
	scanner, err := scrubPin()
	if err != nil {
		return err
	}
	b, err := rehearsalBatch(closes, syntheticMedia, scanner)
	if err != nil {
		return err
	}
	id := frozen{Opened: time.Now().UTC(), Close: b.Closes, Media: syntheticMedia, Pin: batchPin(b), Scan: b.Scan}
	people := make([]identity, 0, 81)
	codes := make(map[string][]string)
	for _, tier := range tiers {
		count := 40
		if tier == Owner {
			count = 1
		}
		for i := 1; i <= count; i++ {
			label := fmt.Sprintf("%s-%02d", tier, i)
			p := identity{Label: label, Person: token(), Tier: tier, Codes: make(map[string]string)}
			for range 2 {
				code := token()
				p.Codes[probe.Digest([]byte(code))] = token()
				codes[label] = append(codes[label], code)
			}
			people = append(people, p)
		}
	}
	if err := l.write("identities.json", people, false); err != nil {
		return err
	}
	if err := l.write("local-codes.json", codes, false); err != nil {
		return err
	}
	return l.write("batch.json", id, true)
}

func openEngine(dir string, now func() time.Time) (_ *engine, retErr error) {
	l, err := openLedger(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if retErr != nil {
			l.close()
		}
	}()
	var f frozen
	if err := l.read("batch.json", &f); err != nil {
		return nil, err
	}
	if f.Opened.IsZero() || !f.Opened.Before(f.Close) {
		return nil, errors.New("invalid frozen arena schedule")
	}
	b, err := rehearsalBatch(f.Close, f.Media, f.Scan.ScannerDigest)
	if err != nil {
		return nil, err
	}
	if batchPin(b) != f.Pin || !reflect.DeepEqual(f.Scan, b.Scan) {
		return nil, errors.New("frozen arena batch does not match this version")
	}
	b.Pin = f.Pin
	e := &engine{batch: b, ledger: l, now: now, random: rand.IntN, clock: f.Opened, changed: make(chan struct{}, 1)}
	e.reset()
	for name, value := range map[string]any{
		"identities.json": &e.identities, "limits.json": &e.debits,
	} {
		if err := l.read(name, value); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		} else if name == "identities.json" && err != nil {
			return nil, err
		}
	}
	e.entries, err = l.replay()
	if err != nil {
		return nil, err
	}
	erasing := make(map[string]bool)
	for _, p := range e.identities {
		erasing[p.Person] = p.Erasing
	}
	for _, entry := range e.entries {
		if !erasing[entry.Person] {
			e.apply(entry)
		}
	}
	if err := e.loadCuts(); err != nil {
		return nil, err
	}
	if err := e.erasePending(e.now()); err != nil {
		return nil, err
	}
	if err := e.advance(e.now()); err != nil {
		return nil, err
	}
	for _, tier := range tiers {
		if previous := e.latest(tier); previous != nil {
			for _, x := range e.entries {
				if x.Seq > previous.Cutoff && x.Kind == "revoke" && e.sessions[x.ID].Tier == tier {
					if err := e.correct(e.now(), tier, "session "+x.Status); err != nil {
						return nil, err
					}
					break
				}
			}
		}
	}
	return e, nil
}

func (e *engine) reset() {
	e.sessions = make(map[string]*session)
	e.current = make(map[string]string)
	e.draws = make(map[string]*assignment)
	e.timing = make(map[string]*observation)
}

func (e *engine) apply(entry event) {
	switch entry.Kind {
	case "login":
		s := *entry.Session
		e.sessions[s.ID] = &s
		e.current[s.Person] = s.ID
	case "draw":
		d := *entry.Draw
		e.draws[d.Handle] = &d
		e.sessions[d.Session].Last = entry.At
	case "skip", "expired":
		d := e.draws[entry.ID]
		d.Ended = entry.Kind
		delete(e.timing, d.Handle)
	case "view":
		d := e.draws[entry.ID]
		d.Credit = entry.Credit
		e.sessions[d.Session].Last = entry.At
	case "vote":
		d := e.draws[entry.ID]
		d.Vote, d.Ended = entry.Vote, "voted"
		s := e.sessions[d.Session]
		s.Last = entry.At
		if entry.Status != "" {
			s.Status = entry.Status
		}
		delete(e.timing, d.Handle)
	case "finish", "revoke":
		s := e.sessions[entry.ID]
		s.Status, s.Receipt = entry.Status, entry.Session.Receipt
	case "retired":
		e.retired = true
	}
	if entry.At.After(e.clock) {
		e.clock = entry.At
	}
}

func (e *engine) commit(entry event) error {
	committed, err := e.ledger.commit(entry)
	if err != nil {
		return err
	}
	e.entries = append(e.entries, committed)
	e.apply(committed)
	return nil
}

func (e *engine) login(now time.Time, code, consent, device string) (*session, error) {
	if consent != notice || !now.Before(e.batch.Closes) || e.retired {
		return nil, failure(403, "current consent and an open batch are required")
	}
	hash := probe.Digest([]byte(code))
	for i := range e.identities {
		p := &e.identities[i]
		cred := p.Codes[hash]
		if cred == "" || p.Erasing {
			continue
		}
		for _, old := range e.sessions {
			if old.Person == p.Person && old.Status == "" {
				if err := e.finish(now, old); err != nil {
					return nil, err
				}
			}
		}
		// Spend the local challenge first. An interrupted login requires the
		// separately provisioned recovery code.
		delete(p.Codes, hash)
		if err := e.ledger.write("identities.json", e.identities, false); err != nil {
			return nil, err
		}
		if device == "" {
			device = token()
		}
		s := &session{ID: token(), CSRF: token(), Person: p.Person, Credential: cred, Device: device,
			Tier: p.Tier, Consent: consent, Last: now}
		if err := e.commit(event{At: now, Kind: "login", Person: p.Person, Session: s}); err != nil {
			return nil, err
		}
		return s, nil
	}
	return nil, failure(403, "local credential is invalid or spent")
}

func (e *engine) outstanding(person string) *assignment {
	for _, draw := range e.draws {
		if draw.Person == person && draw.Ended == "" {
			return draw
		}
	}
	return nil
}

func (e *engine) finish(now time.Time, s *session) error {
	if s.Receipt != "" {
		return nil
	}
	if d := e.outstanding(s.Person); d != nil && d.Session == s.ID {
		if err := e.commit(event{At: now, Kind: "skip", Person: s.Person, ID: d.Handle}); err != nil {
			return err
		}
	}
	status := s.Status
	if status == "" {
		checked, missed := false, false
		for _, d := range e.draws {
			if d.Session == s.ID && d.Check != "" {
				checked = checked || d.Vote != nil
				missed = missed || d.Vote == nil
			}
		}
		status = "ineligible"
		if checked && !missed {
			status = "passed"
		}
	}
	temp := session{Receipt: token()}
	if err := e.commit(event{At: now, Kind: "finish", Person: s.Person, ID: s.ID, Status: status, Session: &temp}); err != nil {
		return err
	}
	return e.firstCut(now, s.Tier)
}

func (e *engine) expireLimits(now time.Time) error {
	unexpired := slices.DeleteFunc(e.debits, func(d debit) bool { return !d.At.Add(time.Hour).After(now) })
	if len(unexpired) == len(e.debits) {
		return nil
	}
	e.debits = unexpired
	return e.ledger.write("limits.json", e.debits, false)
}

func (e *engine) withdraw(now time.Time, person string) error {
	for i := range e.identities {
		if e.identities[i].Person == person {
			e.identities[i].Erasing = true
			if err := e.ledger.write("identities.json", e.identities, false); err != nil {
				return err
			}
			return e.erasePending(now)
		}
	}
	return failure(403, "session is unavailable")
}
