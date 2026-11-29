// Package repeats computes ranked five-slot build summaries and run-bootstrap ranks.
package repeats

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"automagik.si/lmark/internal/endstate"
	"automagik.si/lmark/internal/score"
	"automagik.si/lmark/internal/verdict"
)

const Slots = 5

type Attempt struct {
	RunID, RerunOf string
	// RankedLaunch is the registration's verified fresh official launch
	// eligibility, including task, mode and cohort pins.
	RankedLaunch    bool
	Started         bool
	End             endstate.Outcome
	CapHits         []string
	Gate            string
	HardFindings    []string
	ScoreSnapshotID string
	Score           *score.Result
}

type Histories [Slots][]Attempt

type PassStatus string

const (
	PassFive PassStatus = "pass^5"
	Failed   PassStatus = "failed"
	Pending  PassStatus = "pending"
)

type FailureRate struct {
	Failures, Attempts int
}

type Ledger struct {
	Histories             Histories
	Counted               [Slots]*Attempt
	PassFive              PassStatus
	Passes, GateFailures  int
	MissingGate, Unfilled int
	Hard, UnverifiedScore int
	SystemGate, All       FailureRate
	Score                 Summary
	Showcase              *Attempt
}

// SummarizeLedger consumes histories in registered slot and linked rerun
// order. A missing observation on a counted run leaves that slot occupied.
func SummarizeLedger(histories Histories) (Ledger, error) {
	var out Ledger
	var scores [Slots]Observation
	var best *big.Rat
	seen := make(map[string]bool)
	var systemPrefix string
	for i, history := range histories {
		out.Histories[i] = slices.Clone(history)
		var previous *Attempt
		var previousN int64
		for j := range out.Histories[i] {
			a := &out.Histories[i][j]
			n, err := verdict.RunNumber(a.RunID)
			if err != nil || n < 1 || seen[a.RunID] {
				return Ledger{}, fmt.Errorf("slot %d: invalid or repeated run %q", i+1, a.RunID)
			}
			prefix := a.RunID[:strings.LastIndexByte(a.RunID, '/')]
			if systemPrefix != "" && systemPrefix != prefix {
				return Ledger{}, fmt.Errorf("slot %d: %s belongs to another task or system", i+1, a.RunID)
			}
			systemPrefix = prefix
			seen[a.RunID] = true
			if !a.RankedLaunch {
				return Ledger{}, fmt.Errorf("slot %d: %s is ineligible for a ranked launch", i+1, a.RunID)
			}
			if previous == nil {
				if a.RerunOf != "" {
					return Ledger{}, fmt.Errorf("slot %d: first attempt %s has a rerun predecessor", i+1, a.RunID)
				}
			} else if previous.End.ChargedTo != "infra" || a.RerunOf != previous.RunID || n <= previousN {
				return Ledger{}, fmt.Errorf("slot %d: %s is not a linked later rerun of an infra attempt", i+1, a.RunID)
			}
			if err := validateAttempt(*a); err != nil {
				return Ledger{}, err
			}
			if a.Started {
				out.All.Attempts++
				if a.Gate != verdict.Pass {
					out.All.Failures++
				}
			}
			previous, previousN = a, n
		}
		if previous == nil || previous.End.ChargedTo != "system" {
			out.Unfilled++
			scores[i].Missing = "slot has no counted build"
			continue
		}
		a := previous
		out.Counted[i] = a
		switch a.Gate {
		case verdict.Pass:
			out.Passes++
			out.SystemGate.Attempts++
		case verdict.Fail:
			out.GateFailures++
			out.SystemGate.Attempts++
			out.SystemGate.Failures++
		default:
			out.MissingGate++
		}
		if len(a.HardFindings) > 0 {
			out.Hard++
		}
		value, err := verifiedScore(*a)
		if err != nil {
			return Ledger{}, err
		}
		if value == nil {
			out.UnverifiedScore++
			scores[i].Missing = "score/0.3 unverified"
			continue
		}
		scores[i].Value = value
		if best == nil || value.Cmp(best) > 0 {
			best, out.Showcase = value, a
		}
	}
	switch {
	case out.GateFailures > 0:
		out.PassFive = Failed
	case out.Passes == Slots:
		out.PassFive = PassFive
	default:
		out.PassFive = Pending
	}
	summary, err := Summarize(scores)
	out.Score = summary
	return out, err
}

// SummarizeLayer binds measurements to the same counted runs as score/0.3.
// An unfilled slot remains pending even when earlier infra attempts have data.
func (l Ledger) SummarizeLayer(byRun map[string]Observation) (Summary, error) {
	var observations [Slots]Observation
	for i, attempt := range l.Counted {
		if attempt == nil {
			observations[i].Missing = "slot has no counted build"
			continue
		}
		observations[i] = byRun[attempt.RunID]
	}
	return Summarize(observations)
}

func validateAttempt(a Attempt) error {
	switch a.Gate {
	case "", verdict.Unverified, verdict.Pass, verdict.Fail:
	default:
		return fmt.Errorf("run %s has unknown app gate status %q", a.RunID, a.Gate)
	}
	switch a.End.State {
	case "":
		if a.End.ChargedTo == "" && (a.Gate == "" || a.Gate == verdict.Unverified) {
			return nil
		}
	case endstate.InfraFail:
		if a.End.ChargedTo == "infra" {
			return nil
		}
	case endstate.Done, endstate.Blocked, endstate.Error, endstate.Exited, endstate.Stalled:
		if a.End.ChargedTo == "system" && a.Started {
			return nil
		}
	}
	return fmt.Errorf("run %s has inconsistent end state, attribution or launch status", a.RunID)
}

func verifiedScore(a Attempt) (*big.Rat, error) {
	if a.Gate == verdict.Fail || len(a.HardFindings) > 0 {
		if a.Score != nil && a.Score.Status == "scored" {
			return nil, fmt.Errorf("run %s has a scored snapshot despite a decisive zero", a.RunID)
		}
		return new(big.Rat), nil
	}
	if a.Score == nil || a.Score.Status != "scored" {
		return nil, nil
	}
	if a.Gate != verdict.Pass || a.ScoreSnapshotID == "" || a.Score.Layer == nil {
		return nil, fmt.Errorf("run %s lacks passing gate evidence, score snapshot ID or unrounded score", a.RunID)
	}
	value, ok := new(big.Rat).SetString(*a.Score.Layer)
	if !ok || value.Cmp(big.NewRat(50, 1)) < 0 || value.Cmp(big.NewRat(2000, 1)) > 0 {
		return nil, fmt.Errorf("run %s has invalid unrounded score/0.3", a.RunID)
	}
	return value, nil
}
