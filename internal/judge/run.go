package judge

import (
	"context"
	"errors"
	"maps"
	"slices"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/probe"
)

// Run uses the private ledger for idempotency and can aggregate saved calls
// without making new ones. Each schedule's allowance is serialized by a lock.
func (r Runner) Run(ctx context.Context, id string, replay bool) (string, bool, error) {
	m, err := r.loadManifest(id)
	if err != nil {
		return "", false, err
	}
	if !replay && (m.Commit != r.Commit || m.Binary != r.Blind.ScannerDigest) {
		return "", false, errors.New("use the verifier binary and commit frozen with this judge manifest")
	}
	if m.Rubric != probe.Digest([]byte(rubric)) || m.Schema != probe.Digest([]byte(responseSchema)) || m.Panel != probe.Digest(panelJSON) {
		return "", false, errors.New("judge contract differs from the frozen manifest")
	}
	unlock, err := r.lock(ctx, id)
	if err != nil {
		return "", false, err
	}
	defer unlock()
	l, err := loadLedger(r.Blind.Store, id, m)
	if err != nil {
		return "", false, err
	}
	decisions, err := r.reviews(id, m)
	if err != nil {
		return "", false, err
	}
	if !replay {
		// Run scoring calls first across the schedule. Audit calls have their
		// own eligibility and cannot displace an earlier scoring reservation.
		for _, audit := range []bool{false, true} {
			for _, pair := range m.Pairs {
				if err := r.runPair(ctx, l, m.Plan.Allowance, pair, decisions, audit); err != nil {
					return "", false, err
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	return publish(l, m, decisions)
}

func (r Runner) runPair(ctx context.Context, l *ledger, limit Allowance, pair frozenPair, decisions []adjudication, audit bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if pair.Unavailable != "" || l.handoff[pair.Package] != "" || confirmedRun(pair, decisions) != "" || hasUnresolved(l, pair, decisions) {
		return nil
	}
	var checked blind.CheckedPair
	for _, a := range pair.Assignments {
		if a.Audit != audit {
			continue
		}
		for _, order := range orders {
			prev := ""
			for n := 1; n <= 2; n++ {
				spec := callSpec(l.manifest, pair, a, order, n, prev)
				id, err := jcs.SHA256Key(spec)
				if err != nil {
					return err
				}
				entry, exists := l.calls[id]
				if !exists {
					if l.canCall(limit, spec) != "" {
						break
					}
					if checked.Orders == nil {
						checked, err = r.checkPair(ctx, pair.Package)
						if err != nil || !maps.Equal(pair.Orders, pinOrders(checked)) {
							l.handoff[pair.Package] = "frozen blind handoff unavailable"
							return ctx.Err()
						}
					}
					bindings := checked.Sides
					if order == "BA" {
						bindings[0], bindings[1] = bindings[1], bindings[0]
					}
					if err := l.call(ctx, spec, id, checked.Orders[order], bindings); err != nil {
						return err
					}
					entry = l.calls[id]
					if !audit && checkAllegations(entry, pair, decisions) {
						return nil
					}
				}
				if !entry.retryable() {
					break
				}
				prev = id
			}
		}
	}
	return nil
}

func hasUnresolved(l *ledger, pair frozenPair, decisions []adjudication) bool {
	return slices.ContainsFunc(l.byPair[pair.Package], func(a attempt) bool {
		return !a.Start.Assignment.Audit && checkAllegations(a, pair, decisions)
	})
}

func orderSide(order, side string) int {
	if order == "AB" && side == "A" || order == "BA" && side == "B" {
		return 0
	}
	return 1
}
