package arena

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/rating"
	"automagik.si/lmark/internal/scrub"
)

const estimator = "bradley-terry-sandwich/1"

func scrubPin() (string, error) { return scrub.RunningBinaryDigest() }

func batchPin(b batch) string {
	pins := [2]string{probe.Digest([]byte(one)), probe.Digest([]byte(two))}
	data, _ := json.Marshal([]any{rules, view, notice, b.Closes, b.Roster, b.Sides, b.Checks, b.Text, b.Scan, pins})
	return probe.Digest(data)
}

type metrics struct {
	Issued, Expired, Skipped, Checks, CorrectChecks, Purged, Repeats, TimeRejects, Limited int
}

// Cut is the retained private aggregate. It has no person or device keys and
// contains the complete input needed by the existing rating implementation.
type Cut struct {
	ID, Digest, Previous, Reason         string
	Supersedes                           []string
	At                                   time.Time
	Cutoff                               uint64
	Tier                                 Tier
	Rules, Pool, Estimator, EvidenceView string
	Roster                               rating.Roster
	Input                                rating.Receipt
	Policy                               rating.CutPolicy
	Metrics                              metrics
	Result                               rating.Result
}

func cutPath(id string) string { return "cuts/" + strings.ReplaceAll(id, "/", "-") + ".json" }

func (c Cut) digest() string {
	c.Digest = ""
	data, _ := json.Marshal(c)
	return probe.Digest(data)
}

func (e *engine) loadCuts() error {
	names, err := e.ledger.contents("cuts")
	if err != nil {
		return err
	}
	for _, name := range names {
		var c Cut
		if err := e.ledger.read("cuts/"+name, &c); err != nil {
			return err
		}
		if cutPath(c.ID) != "cuts/"+name || c.digest() != c.Digest {
			return errors.New("arena cut does not match its digest")
		}
		e.cuts = append(e.cuts, c)
	}
	return nil
}

func (e *engine) latest(tier Tier) *Cut {
	for i := len(e.cuts) - 1; i >= 0; i-- {
		if e.cuts[i].Tier == tier {
			return &e.cuts[i]
		}
	}
	return nil
}

func (e *engine) aggregate(tier Tier) (rating.Receipt, metrics, map[string]int, error) {
	var counted []rating.Ballot
	var m metrics
	excluded := make(map[string]int)
	for _, d := range e.draws {
		s := e.sessions[d.Session]
		if s.Tier != tier {
			continue
		}
		m.Issued++
		switch d.Ended {
		case "expired":
			m.Expired++
		case "skip":
			m.Skipped++
		}
		if d.Vote == nil {
			continue
		}
		if d.Check != "" {
			m.Checks++
			if d.Check == d.Vote.Outcome {
				m.CorrectChecks++
			}
			excluded["control"]++
			continue
		}
		if s.Status == "passed" {
			counted = append(counted, rating.Ballot{A: d.Runs[0], B: d.Runs[1], Voter: s.Person, Outcome: d.Vote.Outcome})
		} else {
			status := s.Status
			if status == "" {
				status = "open"
			}
			excluded[status]++
		}
	}
	for _, s := range e.sessions {
		if s.Tier == tier && s.Status == "purged" {
			m.Purged++
		}
	}
	for _, x := range e.entries {
		if x.Kind != "metric" || e.sessions[x.ID] == nil || e.sessions[x.ID].Tier != tier {
			continue
		}
		switch x.Status {
		case "time":
			m.TimeRejects++
		case "repeat":
			m.Repeats++
		case "limited":
			m.Limited++
		}
	}
	receipt, err := rating.Aggregate(e.batch.Roster, counted)
	return receipt, m, excluded, err
}

func (e *engine) firstCut(now time.Time, tier Tier) error {
	if e.latest(tier) != nil {
		return nil
	}
	return e.cut(now, tier, "first counted vote", nil)
}

func (e *engine) correct(now time.Time, tier Tier, reason string) error {
	return e.cut(now, tier, reason, e.affected(tier))
}

// affected conservatively links all older tier cuts that predate a correction
// from the first eligible finalization of an affected session.
func (e *engine) affected(tier Tier) []string {
	erasing := make(map[string]bool)
	for _, p := range e.identities {
		erasing[p.Person] = p.Erasing && p.Tier == tier
	}
	var first uint64
	for _, x := range e.entries {
		if x.Kind != "finish" || x.Status != "passed" {
			continue
		}
		s := e.sessions[x.ID]
		invalidated := s != nil && s.Tier == tier && (s.Status == "held" || s.Status == "revoked" || s.Status == "purged")
		if (erasing[x.Person] || invalidated) && (first == 0 || x.Seq < first) {
			first = x.Seq
		}
	}
	var ids []string
	for _, c := range e.cuts {
		if c.Tier == tier && first > 0 && c.Cutoff >= first {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func (e *engine) cut(now time.Time, tier Tier, reason string, supersedes []string) error {
	input, m, excluded, err := e.aggregate(tier)
	if err != nil {
		return err
	}
	previous := e.latest(tier)
	closing := reason == "batch close" || !now.Before(e.batch.Closes) && reason != "UTC day end"
	switch reason {
	case "first counted vote":
		if len(input.Pairs) == 0 || closing {
			return nil
		}
	case "UTC day end":
		if previous == nil || reflect.DeepEqual(previous.Input, input) && previous.Metrics == m && reflect.DeepEqual(previous.Policy.Exclusions, excluded) {
			return nil
		}
	case "batch close":
		if previous != nil && previous.Policy.AtClosingCut {
			return nil
		}
	default: // correction
		if previous == nil || reflect.DeepEqual(previous.Input, input) {
			return nil
		}
	}
	ratingTier := rating.Validated
	if tier == Public {
		ratingTier = rating.Public
	}
	policy := rating.CutPolicy{Tier: ratingTier, AtClosingCut: closing, Exclusions: excluded}
	fit, err := rating.Evaluate(e.batch.Roster, input, policy)
	if err != nil {
		return err
	}
	prefix := "arena/" + now.UTC().Format(time.DateOnly) + "/"
	n := 1
	for _, existing := range e.cuts {
		if strings.HasPrefix(existing.ID, prefix) {
			n++
		}
	}
	c := Cut{
		ID: fmt.Sprintf("%s%06d", prefix, n), Reason: reason, At: now.UTC(), Tier: tier, Cutoff: e.ledger.seq,
		Rules: rules, Pool: string(tier) + "/1", Estimator: estimator, EvidenceView: e.batch.Pin,
		Roster: e.batch.Roster, Input: input, Policy: policy, Result: fit, Metrics: m, Supersedes: supersedes,
	}
	if previous != nil {
		c.Previous = previous.ID
	}
	c.Digest = c.digest()
	if err := e.ledger.write(cutPath(c.ID), c, true); err != nil {
		return err
	}
	e.cuts = append(e.cuts, c)
	return nil
}

func (e *engine) erasePending(now time.Time) error {
	people, labels := make(map[string]bool), make(map[string]bool)
	for _, p := range e.identities {
		if p.Erasing {
			people[p.Person], labels[p.Label] = true, true
		}
	}
	if len(people) == 0 {
		return nil
	}
	entries := e.entries
	retiring := !now.Before(e.batch.Closes.Add(retention))
	var affected [3][]string
	for i, tier := range tiers {
		affected[i] = e.affected(tier)
	}
	if err := e.commit(event{At: now, Kind: "erasure"}); err != nil {
		return err
	}
	e.entries = slices.DeleteFunc(slices.Clone(e.entries), func(x event) bool { return people[x.Person] })
	presence, sessions := e.timing, e.sessions
	e.reset()
	for _, x := range e.entries {
		e.apply(x)
	}
	for handle, state := range presence {
		if e.draws[handle] != nil {
			e.timing[handle] = state
		}
	}
	for sid, live := range sessions {
		if s := e.sessions[sid]; s != nil {
			s.Last = live.Last
		}
	}
	if !retiring {
		for i, tier := range tiers {
			if err := e.cut(now, tier, "consent withdrawal", affected[i]); err != nil {
				return err
			}
		}
	}
	if err := e.ledger.erase(entries, people); err != nil {
		return err
	}
	e.debits = slices.DeleteFunc(e.debits, func(d debit) bool {
		for person := range people {
			if d.Limits[0] == probe.Digest([]byte(person)) {
				return true
			}
		}
		return false
	})
	if err := e.ledger.write("limits.json", e.debits, false); err != nil {
		return err
	}
	var codes map[string][]string
	if err := e.ledger.read("local-codes.json", &codes); err != nil {
		return err
	}
	for label := range labels {
		delete(codes, label)
	}
	if err := e.ledger.write("local-codes.json", codes, false); err != nil {
		return err
	}
	e.identities = slices.DeleteFunc(e.identities, func(p identity) bool { return p.Erasing })
	return e.ledger.write("identities.json", e.identities, false)
}

func (e *engine) retire(now time.Time) error {
	if e.retired {
		return nil
	}
	for i := range e.identities {
		e.identities[i].Erasing = true
	}
	if err := e.ledger.write("identities.json", e.identities, false); err != nil {
		return err
	}
	if err := e.erasePending(now); err != nil {
		return err
	}
	return e.commit(event{At: now, Kind: "retired"})
}
