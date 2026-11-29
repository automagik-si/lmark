package arena

import (
	"errors"
	"reflect"
	"time"

	"automagik.si/lmark/internal/rating"
)

// Review invalidates a local session from its private ballot or close receipt.
// Held or revoked sessions are excluded from later cuts.
func Review(dir, receipt, decision string) error {
	var status string
	switch decision {
	case "hold":
		status = "held"
	case "revoke":
		status = "revoked"
	case "purge":
		status = "purged"
	default:
		return errors.New("decision must be hold, revoke, or purge")
	}
	if receipt == "" {
		return errors.New("a private receipt is required")
	}
	e, err := openEngine(dir, time.Now)
	if err != nil {
		return err
	}
	defer e.ledger.close()
	for _, s := range e.sessions {
		if s.Receipt == receipt {
			return e.revoke(e.now(), s, status)
		}
	}
	for _, d := range e.draws {
		if d.Vote != nil && d.Vote.Receipt == receipt {
			return e.revoke(e.now(), e.sessions[d.Session], status)
		}
	}
	return errors.New("private receipt is unavailable")
}

// Refit checks and returns an immutable cut. With ledger enabled it reads the
// private event history as of the cutoff and verifies the aggregate as well.
func Refit(dir, id string, ledger bool) (Cut, error) {
	e, err := openEngine(dir, time.Now)
	if err != nil {
		return Cut{}, err
	}
	defer e.ledger.close()
	for _, cut := range e.cuts {
		if cut.ID != id {
			continue
		}
		return e.reproduce(cut, ledger)
	}
	return Cut{}, errors.New("unknown private cut")
}

func (e *engine) reproduce(c Cut, ledger bool) (Cut, error) {
	if ledger {
		replay := &engine{batch: e.batch}
		replay.reset()
		for _, x := range e.entries {
			if x.Seq > c.Cutoff {
				break
			}
			replay.entries = append(replay.entries, x)
			replay.apply(x)
		}
		input, m, excluded, err := replay.aggregate(c.Tier)
		if err != nil {
			return Cut{}, err
		}
		if !reflect.DeepEqual(c.Input, input) || c.Metrics != m || !reflect.DeepEqual(c.Policy.Exclusions, excluded) {
			return Cut{}, errors.New("retained private events cannot reproduce this cutoff")
		}
	}
	result, err := rating.Evaluate(c.Roster, c.Input, c.Policy)
	if err != nil {
		return Cut{}, err
	}
	if !reflect.DeepEqual(c.Result, result) {
		return Cut{}, errors.New("saved rating differs from the aggregate refit")
	}
	return c, nil
}
