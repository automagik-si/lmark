package stability

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/verdict"
)

type Result struct {
	Plan      Plan                   `json:"plan"`
	Outcome   string                 `json:"outcome"`
	Guards    []verdict.Guard        `json:"guards"`
	Block     []Observation          `json:"block"`
	SoakRun   *Observation           `json:"soak_run"`
	Events    map[string]*EventTotal `json:"events"`
	Gaps      []GapObservation       `json:"gaps,omitempty"`
	Spread    *Spread                `json:"spread"`
	Soak      *Soak                  `json:"soak"`
	StartedAt *time.Time             `json:"started_at"`
	Closed    *Closure               `json:"closed"`
}

type Closure struct {
	Reason string     `json:"reason"`
	RunID  string     `json:"run_id"`
	At     *time.Time `json:"at"`
}

type Observation struct {
	verdict.Link
	verdict.ConfigKeys
	verdict.Times
	Gate      verdict.GateResult `json:"gate"`
	RerunOf   *string            `json:"rerun_of"`
	Output    *int64             `json:"output_tokens"`
	Exclusive *bool              `json:"exclusive"`
	Engine    verdict.Engine     `json:"engine"`
	Events    verdict.Events     `json:"events"`
	Missing   []verdict.Missing  `json:"missing"`
	Included  bool               `json:"included"`
}

type EventTotal struct {
	Count    *int64   `json:"count"`
	Observed int64    `json:"observed"`
	Missing  []string `json:"missing,omitempty"`
}

var eventNames = []string{"crashes", "oom_events", "preemptions", "relay_drops", "engine_restarts"}

type series struct {
	out        Result
	gaps       map[string]Gap
	continuity []string
	controlKey string
	promptHash any
	engine     verdict.EnginePoint
	previous   *verdict.Record
}

func Evaluate(p Plan, store string) (Result, error) {
	if err := validatePlan(p); err != nil {
		return Result{}, err
	}
	s := series{
		out:  Result{Plan: p, Block: []Observation{}, StartedAt: p.StartedAt, Events: map[string]*EventTotal{}},
		gaps: map[string]Gap{}, engine: verdict.EnginePoint{Instance: p.EngineInstance},
	}
	for _, name := range eventNames {
		s.out.Events[name] = &EventTotal{}
	}
	for _, gap := range p.Gaps {
		s.gaps[gap.BeforeRun] = gap
	}
	var times []*big.Rat
	for _, id := range p.Runs {
		r, err := verdict.Load(store, id)
		if err != nil {
			return Result{}, err
		}
		row := observe(r)
		if s.out.Closed == nil {
			if err := s.include(r, &row, false); err != nil {
				return Result{}, err
			}
			if s.out.Closed == nil {
				if wall := r.Times.PositiveWall(); wall != nil {
					times = append(times, wall)
				}
			}
		}
		s.out.Block = append(s.out.Block, row)
	}
	complete := s.out.Closed == nil && len(p.Runs) == p.N
	if len(p.Runs) > p.N {
		s.out.Guards = append(s.out.Guards, verdict.Check("consecutive_block", false, "ledger has more attempts than the declared block"))
	} else if complete {
		s.out.Guards = append(s.out.Guards, verdict.Check("consecutive_block", true, ""))
	} else if s.out.Closed == nil {
		s.out.Guards = append(s.out.Guards, verdict.Unknown("consecutive_block", fmt.Sprintf("need %d consecutive gated runs", p.N)))
	}
	if complete && len(times) == p.N {
		spread, guards := measureSpread(times)
		s.out.Spread = spread
		s.out.Guards = append(s.out.Guards, guards...)
	} else {
		s.out.Guards = append(s.out.Guards, verdict.Unknown("spread", "need measured positive times for the entire declared consecutive block"))
	}

	soakGuard := verdict.Unknown("soak", "need a separate soak run after the complete consecutive block")
	if p.Soak.RunID != "" {
		r, err := verdict.Load(store, p.Soak.RunID)
		if err != nil {
			return Result{}, err
		}
		row := observe(r)
		if complete {
			if err := s.include(r, &row, true); err != nil {
				return Result{}, err
			}
			if row.Included {
				soak, guard := measureSoak(p.Soak, r)
				s.out.Soak, soakGuard = &soak, guard
			}
			if s.out.Closed == nil {
				s.close(r, r.Times.End, "soak ended")
			}
		}
		s.out.SoakRun = &row
	}
	s.out.Guards = append(s.out.Guards, soakGuard)
	if len(s.continuity) != 0 {
		s.out.Guards = append(s.out.Guards, verdict.Unknown("continuous_observation", strings.Join(s.continuity, "; ")))
	} else if s.previous != nil {
		s.out.Guards = append(s.out.Guards, verdict.Check("continuous_observation", true, ""))
	}
	s.finishEvents()
	s.out.Outcome = "pass"
	for _, guard := range s.out.Guards {
		if guard.Status == verdict.Fail {
			s.out.Outcome = "fail"
			break
		}
		if guard.Status == verdict.Unverified {
			s.out.Outcome = "inconclusive"
		}
	}
	return s.out, nil
}

func observe(r verdict.Record) Observation {
	return Observation{
		Link: r.Link, ConfigKeys: r.Run.ConfigKeys, Times: r.Times, Gate: r.Gate.Result(),
		RerunOf: r.Run.RerunOf, Output: r.Telemetry.Tokens.Output, Exclusive: r.Telemetry.Exclusive,
		Engine: r.Engine, Events: r.Events(), Missing: r.Missing,
	}
}

func (s *series) include(r verdict.Record, row *Observation, soak bool) error {
	start := r.Times.Start
	if s.out.StartedAt == nil {
		s.out.StartedAt = start
	}
	previousEnd := s.out.StartedAt
	if s.previous != nil {
		previousEnd = s.previous.Times.End
	}
	if err := s.interval(r, previousEnd, start); err != nil || s.out.Closed != nil {
		return err
	}

	if r.StartEngine().Differs(s.engine) {
		if err := s.addRestart(r.ID); err != nil {
			return err
		}
		s.close(r, start, "engine instance changed before this run")
		return nil
	}

	controlKey, err := jcs.SHA256Key(r.StableInputs())
	if err != nil {
		return fmt.Errorf("run %s has invalid controlled inputs: %w", r.ID, err)
	}
	prompt := verdict.Object(r.Data["prompt"])["source_sha256"]
	if s.controlKey == "" {
		if row.ConfigKeys != s.out.Plan.Configuration {
			s.out.Guards = append(s.out.Guards, verdict.Check("controlled_inputs", false, "first attempt differs from the declared configuration keys"))
			s.close(r, start, "declared configuration differs")
			return nil
		}
		s.controlKey, s.promptHash = controlKey, prompt
	} else if s.controlKey != controlKey || (!soak && prompt != s.promptHash) || r.Run.SystemID != s.previous.Run.SystemID {
		s.out.Guards = append(s.out.Guards, verdict.Check("controlled_inputs", false, r.ID+" changes a controlled input"))
		s.close(r, start, "controlled input changed")
		return nil
	}

	row.Included = true
	observed, err := s.addEvents(r.ID, row.Events)
	if err != nil {
		return err
	}
	if r.Telemetry.Crashes == nil && r.ObservedCrashes > 0 {
		s.out.Events["crashes"].Missing = append(s.out.Events["crashes"].Missing, r.ID+" has incomplete crash coverage")
	}
	guardName := "consecutive_block"
	if soak {
		guardName = "soak_run"
	}
	qualification := qualify(r, row.Gate, guardName)
	if qualification.Status != verdict.Pass {
		s.out.Guards = append(s.out.Guards, qualification)
	}
	switch {
	case observed != "":
		s.close(r, r.Times.End, "observed "+observed)
	case qualification.Status != verdict.Pass:
		s.close(r, r.Times.End, qualification.Reason)
	case s.previous != nil && r.Run.N != s.previous.Run.N+1:
		s.out.Guards = append(s.out.Guards, verdict.Unknown("consecutive_block", "gap in run numbers before "+r.ID))
		s.close(r, start, "gap in run numbers")
	case row.Exclusive != nil && !*row.Exclusive:
		s.continuity = append(s.continuity, r.ID+" records non-exclusive engine use")
		s.close(r, r.Times.End, "exclusive observation lost")
	}
	if row.Exclusive == nil {
		s.continuity = append(s.continuity, r.ID+" lacks verified exclusivity")
	}
	if r.Engine.Before.Instance == "" || r.Engine.After.Instance == "" {
		s.continuity = append(s.continuity, r.ID+" lacks bracketing engine identity")
	}
	if start == nil || r.Times.End == nil || !r.Times.End.After(*start) {
		s.continuity = append(s.continuity, r.ID+" lacks a valid start/end interval")
		s.markMissing(r.ID + " has no complete observation interval")
	}
	s.engine = r.EndEngine().WithFallback(s.engine)
	s.previous = &r
	return nil
}

func qualify(r verdict.Record, gate verdict.GateResult, guardName string) verdict.Guard {
	switch {
	case r.Run.RerunOf != nil:
		return verdict.Check(guardName, false, r.ID+" is a rerun")
	case r.Times.State != "" && r.Times.State != "done":
		return verdict.Check(guardName, false, r.ID+" ended "+r.Times.State)
	case gate.Status == verdict.Fail:
		return verdict.Check(guardName, false, r.ID+" failed app-gate/1")
	case gate.Status == verdict.Unverified:
		return verdict.Unknown(guardName, r.ID+" "+gate.Reason)
	case r.Times.State != "done" || r.Times.Charge != "system":
		return verdict.Unknown(guardName, r.ID+" has no system-charged done verdict")
	default:
		return verdict.Check(guardName, true, "")
	}
}

func (s *series) interval(next verdict.Record, previousEnd, start *time.Time) error {
	// The first run sets the series start when no earlier observation was declared.
	if previousEnd == nil || start == nil {
		return nil
	}
	gap, declared := s.gaps[next.ID]
	switch {
	case start.Before(*previousEnd):
		s.continuity = append(s.continuity, next.ID+" overlaps the prior run or predates the series")
		s.close(next, start, "invalid series chronology")
	case start.Equal(*previousEnd):
		if declared {
			return fmt.Errorf("gap before %s has no interval to cover", next.ID)
		}
	default:
		var row GapObservation
		if declared {
			if !gap.Start.Equal(*previousEnd) || !gap.End.Equal(*start) {
				return fmt.Errorf("gap before %s must span %s to %s", next.ID, previousEnd.Format(time.RFC3339Nano), start.Format(time.RFC3339Nano))
			}
			row = GapObservation{Gap: gap, Source: "manual_override"}
		} else {
			row = deriveGap(s.previous, next, *previousEnd, *start)
		}
		return s.includeGap(next, start, row)
	}
	return nil
}

func (s *series) includeGap(next verdict.Record, start *time.Time, gap GapObservation) error {
	where := "gap before " + next.ID
	instance := verdict.EnginePoint{Instance: gap.Engine}
	if instance.Differs(s.engine) && (gap.Events.Restarts == nil || *gap.Events.Restarts == 0) {
		one := int64(1)
		gap.Events.Restarts = &one
	}
	s.out.Gaps = append(s.out.Gaps, gap)
	observed, err := s.addEvents(where, gap.Events)
	if err != nil {
		return err
	}
	if observed != "" {
		s.close(next, start, "observed "+observed+" in "+where)
		return nil
	}
	if len(gap.Missing) > 0 {
		s.continuity = append(s.continuity, where+": "+strings.Join(gap.Missing, ", "))
	}
	if gap.Exclusive == nil || !*gap.Exclusive {
		s.continuity = append(s.continuity, where+" lacks exclusive observation")
	}
	if gap.Exclusive != nil && !*gap.Exclusive {
		s.close(next, start, "exclusive observation lost in "+where)
	}
	s.engine = instance.WithFallback(s.engine)
	return nil
}

func (s *series) close(r verdict.Record, stamp *time.Time, reason string) {
	s.out.Closed = &Closure{Reason: reason, RunID: r.ID, At: stamp}
}

func (s *series) markMissing(where string) {
	for _, event := range s.out.Events {
		event.Missing = append(event.Missing, where)
	}
}

func (s *series) addRestart(where string) error {
	restarts := s.out.Events["engine_restarts"]
	if restarts.Observed == math.MaxInt64 {
		return fmt.Errorf("engine restart count overflows at %s", where)
	}
	restarts.Observed++
	return nil
}

func (s *series) addEvents(where string, events verdict.Events) (string, error) {
	var found []string
	counts := events.Counts()
	for _, name := range eventNames {
		total := s.out.Events[name]
		count := counts[name]
		if count == nil {
			total.Missing = append(total.Missing, where)
			continue
		}
		if *count < 0 || total.Observed > math.MaxInt64-*count {
			return "", fmt.Errorf("invalid %s count at %s", name, where)
		}
		total.Observed += *count
		if *count > 0 {
			found = append(found, name)
		}
	}
	return strings.Join(found, ", "), nil
}

func (s *series) finishEvents() {
	if s.previous == nil {
		s.markMissing("series has no observed runs")
	} else if s.out.Closed == nil {
		s.markMissing("the declared series observation is incomplete")
	}
	for _, name := range eventNames {
		total := s.out.Events[name]
		if len(total.Missing) == 0 {
			total.Count = &total.Observed
		}
		switch {
		case total.Observed > 0:
			s.out.Guards = append(s.out.Guards, verdict.Check(name, false, fmt.Sprintf("observed %d", total.Observed)))
		case total.Count == nil:
			s.out.Guards = append(s.out.Guards, verdict.Unknown(name, "missing evidence at "+strings.Join(total.Missing, ", ")))
		default:
			s.out.Guards = append(s.out.Guards, verdict.Check(name, true, ""))
		}
	}
}
