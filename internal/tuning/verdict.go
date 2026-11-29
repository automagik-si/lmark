package tuning

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/verdict"
)

type Result struct {
	Plan             Plan            `json:"plan"`
	Outcome          string          `json:"outcome"`
	Guards           []verdict.Guard `json:"guards"`
	Arms             map[string]*Arm `json:"arms"`
	Attempts         []Observation   `json:"attempts"`
	TimeGain         *float64        `json:"time_gain_s"`
	TimeSpread       *float64        `json:"time_spread_s"`
	TokenTolerance   *float64        `json:"token_tolerance"`
	TokenFloor       *float64        `json:"token_floor"`
	PassRateProducts *RateProducts   `json:"pass_rate_products"`
}

type RateProducts struct {
	CandidatePassesTimesBaselineAttempts int64 `json:"p_c_times_a_b"`
	BaselinePassesTimesCandidateAttempts int64 `json:"p_b_times_a_c"`
}

type Arm struct {
	A                     int      `json:"A"`
	P                     int      `json:"P"`
	G                     int      `json:"G"`
	Started               int      `json:"started"`
	SystemSlots           int      `json:"system_slots"`
	Infra                 int      `json:"infra_attempts"`
	VerifierOutages       int      `json:"verifier_outages"`
	NoPassingVerdict      int      `json:"all_attempts_without_pass"`
	Done                  int      `json:"done_with_functioning_verifier"`
	GatePassRate          *float64 `json:"gate_pass_rate"`
	GateFailureRate       *float64 `json:"gate_failure_rate"`
	AllAttemptFailureRate *float64 `json:"all_attempt_failure_rate"`
	CompletionRate        *float64 `json:"completion_rate"`
	MinWall               *float64 `json:"min_wall_s"`
	MedianWall            *float64 `json:"median_wall_s"`
	MaxWall               *float64 `json:"max_wall_s"`
	WallMAD               *float64 `json:"wall_mad_s"`
	MedianOutput          *float64 `json:"median_output_tokens"`
	OutputMAD             *float64 `json:"output_token_mad"`

	walls, outputs []*big.Rat
	m, s, o, u     *big.Rat
}

type Observation struct {
	verdict.Link
	Arm  string `json:"arm"`
	Slot int    `json:"slot"`
	verdict.ConfigKeys
	verdict.Times
	RerunOf   *string            `json:"rerun_of"`
	Gate      verdict.GateResult `json:"gate"`
	InA       bool               `json:"in_A"`
	InG       bool               `json:"in_G"`
	Exclusive *bool              `json:"exclusive"`
	Output    *int64             `json:"output_tokens"`
	Effective any                `json:"effective_value"`
	Engine    verdict.Engine     `json:"engine"`
	Events    verdict.Events     `json:"events"`
	Telemetry map[string]any     `json:"telemetry"`
	Missing   []verdict.Missing  `json:"missing"`
}

func Evaluate(p Plan, store string) (Result, error) {
	if err := validatePlan(p); err != nil {
		return Result{}, err
	}
	out := Result{Plan: p, Arms: map[string]*Arm{Baseline: {}, Candidate: {}}, Attempts: []Observation{}}
	var order, gate, telemetry, controls []string
	seen := map[string]bool{}
	armControls := map[string]map[string]any{}
	var common map[string]any
	approvals := map[int]bool{}
	for _, approval := range p.RestartApprovals {
		approvals[approval.BeforeSlot] = true
	}
	slot, retryOf := 0, ""
	var previousStart, previousEnd *time.Time
	var previousEngine verdict.EnginePoint
	for _, entry := range p.Attempts {
		arm := out.Arms[entry.Arm]
		if arm == nil || seen[entry.RunID] {
			return Result{}, fmt.Errorf("invalid arm or duplicate attempt for %s", entry.RunID)
		}
		seen[entry.RunID] = true
		r, err := verdict.Load(store, entry.RunID)
		if err != nil {
			return Result{}, err
		}
		slotNumber := slot + 1
		if slot >= len(p.Order) || p.Order[slot] != entry.Arm {
			order = append(order, r.ID+" is outside its declared slot")
		}
		if !rerunMatches(r.Run.RerunOf, retryOf) {
			order = append(order, r.ID+" does not link to the previous infrastructure attempt in this slot")
		}
		start := r.Times.OrderTime()
		if start == nil || previousStart != nil && !start.After(*previousStart) ||
			previousEnd != nil && start != nil && start.Before(*previousEnd) {
			order = append(order, r.ID+" does not follow in start order")
		}
		previousStart, previousEnd = start, r.Times.End
		if r.Restarted() || (r.StartEngine().Differs(previousEngine) &&
			(retryOf != "" || !approvals[slotNumber])) {
			controls = append(controls, r.ID+" has an unplanned engine restart")
		}
		previousEngine = r.EndEngine().WithFallback(previousEngine)
		g := r.Gate.Result()
		arm.Started++
		if g.Status != verdict.Pass {
			arm.NoPassingVerdict++
		}
		if g.Outage {
			arm.VerifierOutages++
		}
		infra := g.Outage || r.Times.Charge == "infra" || r.Times.State == "infra-fail"
		charged := r.Times.Charge == "system" && !infra
		if infra {
			arm.Infra++
			retryOf = r.ID
		} else if charged {
			arm.SystemSlots++
			slot++
			retryOf = ""
			if g.Status == verdict.Unverified {
				gate = append(gate, r.ID+" "+g.Reason)
			}
		} else {
			order = append(order, r.ID+" has no charge attribution")
		}

		block, field, effective := intervention(r, p.Field)
		if !infra {
			want := p.Baseline
			if entry.Arm == Candidate {
				want = p.Candidate
			}
			if effective == nil || !equal(effective, want) {
				controls = append(controls, r.ID+" does not verify its declared field value")
			}
			within := controlledInputs(r, block, field, false)
			if prior := armControls[entry.Arm]; prior == nil {
				armControls[entry.Arm] = within
			} else if !equal(prior, within) {
				controls = append(controls, r.ID+" changes controlled inputs within its arm")
			}
			across := controlledInputs(r, block, field, true)
			if common == nil {
				common = across
			} else if !equal(common, across) {
				controls = append(controls, r.ID+" differs on inputs outside the declared intervention")
			}
		}
		inA := charged && g.Status != verdict.Unverified
		inG := inA && r.Times.State == "done" && g.Status == verdict.Pass
		if inA {
			arm.A++
			if g.Status == verdict.Pass {
				arm.P++
			}
			if r.Times.State == "done" {
				arm.Done++
			}
		}
		if inG {
			arm.G++
			telemetry = append(telemetry, arm.collect(r)...)
		}
		out.Attempts = append(out.Attempts, Observation{
			Link: r.Link, Arm: entry.Arm, Slot: slotNumber, ConfigKeys: r.Run.ConfigKeys, Times: r.Times,
			RerunOf: r.Run.RerunOf, Gate: g, InA: inA, InG: inG, Exclusive: r.Telemetry.Exclusive,
			Output: r.Telemetry.Tokens.Output, Effective: effective, Engine: r.Engine, Events: r.Events(),
			Telemetry: telemetryEvidence(r), Missing: r.Missing,
		})
	}
	b, c := out.Arms[Baseline], out.Arms[Candidate]
	b.summarize()
	c.summarize()
	budget := slot == len(p.Order) && retryOf == "" && b.SystemSlots == p.AttemptBudget && c.SystemSlots == p.AttemptBudget
	out.Guards = append(out.Guards,
		evidence("ledger_order", order),
		prerequisite("finished_budget", budget, fmt.Sprintf("need %d system slots per arm", p.AttemptBudget)),
		evidence("controlled_inputs", controls),
		evidence("telemetry", telemetry),
		prerequisite("sample_size", b.G >= 3 && c.G >= 3, "need at least three completed, gate-passing runs per arm"),
	)
	out.compare(b, c, gate)
	out.Outcome = "keep"
	for _, guard := range out.Guards {
		switch guard.Status {
		case verdict.Unverified:
			out.Outcome = "inconclusive"
			return out, nil
		case verdict.Fail:
			out.Outcome = "reject"
		}
	}
	return out, nil
}

func (o *Result) compare(b, c *Arm, gate []string) {
	if b.m == nil || c.m == nil {
		o.Guards = append(o.Guards, verdict.Unknown("time_gain", "missing a complete wall-time distribution"))
	} else {
		gain := new(big.Rat).Sub(b.m, c.m)
		spread := larger(b.s, c.s)
		o.TimeGain, o.TimeSpread = decimal(gain), decimal(spread)
		o.Guards = append(o.Guards, verdict.Check("time_gain", gain.Cmp(spread) > 0, "median improvement must exceed the larger wall-time MAD"))
	}
	if b.o == nil || c.o == nil {
		o.Guards = append(o.Guards, verdict.Unknown("output_tokens", "missing a complete output-token distribution"))
	} else {
		tolerance := larger(b.u, c.u)
		floor := new(big.Rat).Sub(b.o, tolerance)
		o.TokenTolerance, o.TokenFloor = decimal(tolerance), decimal(floor)
		o.Guards = append(o.Guards, verdict.Check("output_tokens", c.o.Cmp(floor) >= 0, "candidate median output falls below the MAD-adjusted baseline floor"))
	}
	products := &RateProducts{int64(c.P) * int64(b.A), int64(b.P) * int64(c.A)}
	o.PassRateProducts = products
	if len(gate) != 0 {
		o.Guards = append(o.Guards, evidence("gate_pass_rate", gate))
	} else if b.A == 0 || c.A == 0 {
		o.Guards = append(o.Guards, verdict.Unknown("gate_pass_rate", "both arms need a nonempty app-gate/1 denominator"))
	} else {
		o.Guards = append(o.Guards, verdict.Check("gate_pass_rate", products.CandidatePassesTimesBaselineAttempts >=
			products.BaselinePassesTimesCandidateAttempts, "candidate app-gate/1 pass rate is lower"))
	}
}

func rerunMatches(actual *string, expected string) bool {
	if expected == "" {
		return actual == nil
	}
	return actual != nil && *actual == expected
}

func prerequisite(name string, ok bool, reason string) verdict.Guard {
	if !ok {
		return verdict.Unknown(name, reason)
	}
	return verdict.Check(name, true, "")
}

func evidence(name string, problems []string) verdict.Guard {
	return prerequisite(name, len(problems) == 0, strings.Join(problems, "; "))
}

func telemetryEvidence(r verdict.Record) map[string]any {
	src := verdict.Object(r.Data["telemetry"])
	out := map[string]any{}
	for _, name := range []string{"wall_split_s", "cache_hit_rate", "kv_peak_fraction", "compactions", "subagents", "sources", "cross_checks"} {
		out[name] = src[name]
	}
	return out
}

func (a *Arm) collect(r verdict.Record) []string {
	var problems []string
	if r.Telemetry.Exclusive == nil || !*r.Telemetry.Exclusive {
		problems = append(problems, r.ID+" lacks exclusive engine telemetry")
	}
	if wall := r.Times.PositiveWall(); wall == nil {
		problems = append(problems, r.ID+" lacks positive measured wall time")
	} else {
		a.walls = append(a.walls, wall)
	}
	if r.Telemetry.Tokens.Output == nil {
		problems = append(problems, r.ID+" lacks measured output tokens")
	} else {
		a.outputs = append(a.outputs, new(big.Rat).SetInt64(*r.Telemetry.Tokens.Output))
	}
	return problems
}

func (a *Arm) summarize() {
	a.GatePassRate = rate(a.P, a.A)
	a.GateFailureRate = rate(a.A-a.P, a.A)
	a.AllAttemptFailureRate = rate(a.NoPassingVerdict, a.Started)
	a.CompletionRate = rate(a.Done, a.A)
	if len(a.walls) > 0 && len(a.walls) == a.G {
		a.m, a.s = distribution(a.walls)
		a.MinWall, a.MedianWall, a.MaxWall, a.WallMAD = decimal(a.walls[0]), decimal(a.m),
			decimal(a.walls[len(a.walls)-1]), decimal(a.s)
	}
	if len(a.outputs) > 0 && len(a.outputs) == a.G {
		a.o, a.u = distribution(a.outputs)
		a.MedianOutput, a.OutputMAD = decimal(a.o), decimal(a.u)
	}
}

func rate(n, d int) *float64 {
	if d == 0 {
		return nil
	}
	v := float64(n) / float64(d)
	return &v
}

func decimal(r *big.Rat) *float64 {
	v, _ := r.Float64()
	return &v
}

func distribution(values []*big.Rat) (m, mad *big.Rat) {
	m = median(values)
	deviations := make([]*big.Rat, len(values))
	for i, v := range values {
		deviations[i] = new(big.Rat).Sub(v, m)
		deviations[i].Abs(deviations[i])
	}
	return m, median(deviations)
}

func median(values []*big.Rat) *big.Rat {
	slices.SortFunc(values, (*big.Rat).Cmp)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return values[middle]
	}
	return new(big.Rat).Quo(new(big.Rat).Add(values[middle-1], values[middle]), big.NewRat(2, 1))
}

func larger(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) > 0 {
		return a
	}
	return b
}
