package arena

import (
	"sort"
	"time"
)

func utcMidnightAfter(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
}

func (e *engine) nextDeadline() time.Time {
	if e.retired {
		return time.Time{}
	}
	if e.batchClosed() {
		next := e.batch.Closes.Add(retention)
		for _, debit := range e.debits {
			next = minTime(next, debit.At.Add(time.Hour))
		}
		return next
	}
	next := minTime(e.batch.Closes, utcMidnightAfter(e.clock))
	for _, s := range e.sessions {
		if s.Receipt == "" {
			next = minTime(next, s.Last.Add(idle))
		}
	}
	for _, d := range e.draws {
		if d.Ended == "" {
			next = minTime(next, d.Expires)
		}
	}
	for _, debit := range e.debits {
		next = minTime(next, debit.At.Add(time.Hour))
	}
	return next
}

func (e *engine) batchClosed() bool {
	for _, tier := range tiers {
		c := e.latest(tier)
		if c == nil || !c.Policy.AtClosingCut {
			return false
		}
	}
	return true
}

func (e *engine) advance(now time.Time) error {
	if e.ledger.dead != nil {
		return errUnavailable
	}
	for deadline := e.nextDeadline(); !deadline.IsZero() && !deadline.After(now); deadline = e.nextDeadline() {
		if err := e.expireLimits(deadline); err != nil {
			return err
		}
		if !deadline.Before(e.batch.Closes.Add(retention)) {
			return e.retire(deadline)
		}
		if e.batchClosed() {
			continue
		}
		dayEnd := deadline.Equal(utcMidnightAfter(e.clock))
		var expired []string
		for h, d := range e.draws {
			if d.Ended == "" && !deadline.Before(d.Expires) {
				expired = append(expired, h)
			}
		}
		sort.Strings(expired)
		for _, h := range expired {
			if err := e.commit(event{At: deadline, Kind: "expired", ID: h, Person: e.draws[h].Person}); err != nil {
				return err
			}
		}
		closing := !deadline.Before(e.batch.Closes)
		for _, s := range e.sortedSessions() {
			if s.Receipt == "" && (closing || !deadline.Before(s.Last.Add(idle))) {
				if err := e.finish(deadline, s); err != nil {
					return err
				}
			}
		}
		for _, tier := range tiers {
			if closing {
				if err := e.cut(deadline, tier, "batch close", nil); err != nil {
					return err
				}
			} else if dayEnd {
				if err := e.cut(deadline.Add(-time.Nanosecond), tier, "UTC day end", nil); err != nil {
					return err
				}
			}
		}
		if deadline.After(e.clock) {
			e.clock = deadline
		}
	}
	if !e.batchClosed() {
		for _, tier := range tiers {
			if err := e.firstCut(now, tier); err != nil {
				return err
			}
		}
	}
	return nil
}
