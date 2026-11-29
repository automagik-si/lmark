package judge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/score"
	"automagik.si/lmark/internal/verdict"
)

const (
	planVersion   = "judge-plan/1"
	manifestGroup = "judge/manifests"
)

type Plan struct {
	Version   string            `json:"version"`
	FamilyMap map[string]string `json:"family_map"`
	Doubles   map[string]string `json:"doubles"`
	Allowance Allowance         `json:"simulated_allowance"`
	Pairs     []PairPlan        `json:"pairs"`
	Reviews   []Review          `json:"grader_reviews,omitempty"`
	Scores    map[string]string `json:"score_snapshots,omitempty"`
	Anchor    string            `json:"rehearsal_anchor,omitempty"`
}

type PairPlan struct {
	Runs    [2]string `json:"runs"`
	Package string    `json:"blind_package"`
	Audit   bool      `json:"audit_related,omitempty"`
}

type Review struct {
	Package     string    `json:"blind_package"`
	Source      SourceRef `json:"source_ab"`
	Disposition string    `json:"disposition"`
	Reason      string    `json:"reason"`
}

type adjudication struct {
	Review
	Run      string               `json:"run_id"`
	Location blind.ReviewLocation `json:"location"`
}

type seat struct {
	Pin
	Double string `json:"double"`
}

type assignment struct {
	Seat   seat    `json:"judge"`
	Audit  bool    `json:"audit_only"`
	Reason string  `json:"reason,omitempty"`
	Own    [2]bool `json:"own_family_sides"`
}

type orderPin struct {
	Body    string `json:"request_body_sha256"`
	Receipt string `json:"scrub_receipt"`
	Size    int    `json:"request_bytes"`
}

type frozenPair struct {
	PairPlan
	Sides              [2]blind.PairSide   `json:"sealed_sides"`
	Orders             map[string]orderPin `json:"orders,omitempty"`
	Assignments        []assignment        `json:"assignments"`
	Starter            string              `json:"starter_sha256,omitempty"`
	TaskVersion        string              `json:"task_version,omitempty"`
	Request            string              `json:"trusted_request_sha256,omitempty"`
	Policy             string              `json:"blind_policy_sha256,omitempty"`
	Unavailable        string              `json:"evidence_pending_reason,omitempty"`
	IndependentPending string              `json:"independent_panel_pending_reason,omitempty"`
}

type manifest struct {
	Version     string         `json:"version"`
	Eligibility string         `json:"eligibility"`
	Task        string         `json:"task"`
	View        string         `json:"view"`
	Commit      string         `json:"commit"`
	Binary      string         `json:"verifier_binary_sha256"`
	Rubric      string         `json:"rubric_sha256"`
	Schema      string         `json:"response_schema_sha256"`
	Panel       string         `json:"panel_sha256"`
	FamilyMap   string         `json:"family_map_sha256"`
	Fallback    string         `json:"fallback"`
	Calibration string         `json:"calibration_status"`
	Plan        Plan           `json:"plan"`
	Pairs       []frozenPair   `json:"pairs"`
	Reviews     []adjudication `json:"verified_grader_reviews"`
}

type Runner struct {
	Blind  blind.Packager
	Commit string
}

// Freeze checks the blind views, resolves exclusions and records the complete
// schedule before any provider double can see a request.
func (r Runner) Freeze(ctx context.Context, plan Plan) (string, error) {
	if err := validatePlan(plan); err != nil {
		return "", err
	}
	if len(r.Commit) != 40 || !probe.IsDigest(r.Blind.ScannerDigest) {
		return "", errors.New("judge freeze requires a repository commit and verifier binary digest")
	}
	familyMap, err := jcs.SHA256Key(plan.FamilyMap)
	if err != nil {
		return "", err
	}
	m := manifest{Version: Version, Eligibility: Eligibility, Task: Task, View: blind.View, Commit: r.Commit,
		Binary: r.Blind.ScannerDigest, Rubric: probe.Digest([]byte(rubric)), Schema: probe.Digest([]byte(responseSchema)), Panel: probe.Digest(panelJSON),
		FamilyMap: familyMap, Fallback: "one same-pin retry after a transient failure with known billing", Calibration: "pending_owner_human_calibration",
		Plan: plan, Pairs: make([]frozenPair, 0, len(plan.Pairs)), Reviews: []adjudication{}}
	var starter, taskVersion, policy string
	verifiedRuns := map[string]blind.PairSide{}
	for _, spec := range plan.Pairs {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		pair := frozenPair{PairPlan: spec, Assignments: []assignment{}}
		checked, err := r.checkPair(ctx, spec.Package)
		if err != nil {
			pair.Unavailable = "blind package unavailable: " + err.Error()
			m.Pairs = append(m.Pairs, pair)
			continue
		}
		if checked.Task != Task || [2]string{checked.Sides[0].RunID, checked.Sides[1].RunID} != spec.Runs {
			return "", errors.New("checked package does not match the frozen task, runs or AB order")
		}
		if starter == "" {
			starter, taskVersion, policy = checked.Starter, checked.TaskVersion, checked.Policy
		}
		if starter != checked.Starter || taskVersion != checked.TaskVersion || policy != checked.Policy {
			return "", errors.New("judge schedule needs matching task, starter and blind policy")
		}
		for _, side := range checked.Sides {
			if prior, ok := verifiedRuns[side.RunID]; ok && (prior.Binding != side.Binding || prior.Revision != side.Revision || prior.Probe != side.Probe || prior.Integrity != side.Integrity) {
				return "", errors.New("run evidence pins differ across frozen comparisons")
			}
			verifiedRuns[side.RunID] = side
		}
		pair.Sides, pair.Orders = checked.Sides, pinOrders(checked)
		pair.Starter, pair.TaskVersion, pair.Policy, pair.Request = checked.Starter, checked.TaskVersion, checked.Policy, checked.Request
		pair.Unavailable = admission(checked.Orders["AB"])
		for _, o := range pair.Orders {
			if int64(o.Size) > panel.MaxInput {
				pair.Unavailable = "one order exceeds the pinned local input limit"
			}
		}
		if pair.Unavailable == "" {
			pair.Assignments, pair.IndependentPending = assign(plan, pair)
		}
		for _, review := range plan.Reviews {
			if review.Package != spec.Package {
				continue
			}
			decision, err := r.adjudicate(ctx, checked, pair, review, m.Reviews)
			if err != nil {
				return "", fmt.Errorf("grader review could not be bound to sealed source: %w", err)
			}
			m.Reviews = append(m.Reviews, decision)
		}
		m.Pairs = append(m.Pairs, pair)
	}
	if len(m.Reviews) != len(plan.Reviews) {
		return "", errors.New("grader review needs a checked package within the schedule")
	}
	for run, id := range plan.Scores {
		if side, ok := verifiedRuns[run]; !ok || score.VerifySnapshot(r.Blind.Store, id, side.Binding) != nil {
			return "", errors.New("original score snapshot does not match the frozen run")
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return r.Blind.Store.Put(manifestGroup, m)
}

func (r Runner) checkPair(ctx context.Context, pin string) (blind.CheckedPair, error) {
	return r.Blind.CheckPair(ctx, pin, panel.Recipient, rubric, []byte(responseSchema), panel.Settings)
}

func pinOrders(checked blind.CheckedPair) map[string]orderPin {
	pinned := make(map[string]orderPin, len(orders))
	for _, order := range orders {
		o := checked.Orders[order]
		pinned[order] = orderPin{o.BodyDigest, o.Receipt, o.Size()}
	}
	return pinned
}

func admission(o blind.CheckedOrder) string {
	for _, side := range o.Evidence() {
		result := side.Result
		if result.Gate != verdict.Pass {
			return "app gate is " + result.Gate + " on side " + side.Side
		}
		if result.Integrity != integrity.Clear && result.Integrity != integrity.SoftOnly {
			return "integrity verdict is " + result.Integrity + " on side " + side.Side
		}
		if len(side.Source) == 0 {
			return "authored source evidence is unavailable on side " + side.Side
		}
		for _, item := range items {
			if !slices.ContainsFunc(result.Execution, func(obs blind.Observation) bool {
				return obs.ID != "" && admissible(item, obs.Probe)
			}) {
				return "required " + item + " execution observation is unavailable on side " + side.Side
			}
		}
	}
	return ""
}

func assign(plan Plan, pair frozenPair) ([]assignment, string) {
	var associated [2]map[string]bool
	for i, side := range pair.Sides {
		if !side.AnswerVerified || len(side.Answers) == 0 {
			return nil, "unknown contestant affiliation: verified relay attribution unavailable"
		}
		associated[i] = map[string]bool{}
		for _, model := range side.Answers {
			lab := plan.FamilyMap[model]
			if lab == "" || lab != side.Families[model] {
				return nil, "unknown contestant affiliation: answering model lacks a matching frozen family"
			}
			associated[i][lab] = true
		}
	}
	fable, astra := panel.Judges[0].Lab, panel.Judges[1].Lab
	cross := (associated[0][fable] || associated[1][fable]) && (associated[0][astra] || associated[1][astra])
	out := []assignment{}
	independent := 0
	for _, pin := range panel.Judges {
		variant := plan.Doubles[pin.Seat]
		own := [2]bool{associated[0][pin.Lab], associated[1][pin.Lab]}
		related := own[0] || own[1]
		if variant == "" || pin.Seat == "third" && !cross || related && !pair.Audit {
			continue
		}
		a := assignment{Seat: seat{pin, variant}, Audit: related, Own: own}
		if related {
			a.Reason = "contestant answered with a model from the judge's lab"
		} else {
			independent++
		}
		out = append(out, a)
	}
	if independent == 0 {
		return out, "pending independent third lab for Fable–Astra representation"
	}
	return out, ""
}

func validatePlan(plan Plan) error {
	if plan.Version != planVersion || !plan.Allowance.valid() || len(plan.Pairs) == 0 || len(plan.Pairs) > 512 {
		return errors.New("invalid judge plan, simulated allowance or pair count")
	}
	if plan.Doubles["fable"] == "" || plan.Doubles["astra"] == "" {
		return errors.New("both primary judge pins must be frozen")
	}
	for name, variant := range plan.Doubles {
		if !slices.ContainsFunc(panel.Judges, func(pin Pin) bool { return pin.Seat == name }) || !validDouble(variant) {
			return errors.New("unknown local judge seat or double")
		}
	}
	for model, lab := range plan.FamilyMap {
		if !label(model) || !label(lab) {
			return errors.New("invalid judge family mapping")
		}
	}
	matches, packages, runs := map[[2]string]bool{}, map[string]bool{}, map[string]bool{}
	for _, pair := range plan.Pairs {
		a, b := pair.Runs[0], pair.Runs[1]
		if !integrity.ValidRunID(a) || !integrity.ValidRunID(b) || !strings.HasPrefix(a, Task+"/") || !strings.HasPrefix(b, Task+"/") ||
			a == b || !probe.IsDigest(pair.Package) || packages[pair.Package] || matches[[2]string{a, b}] || matches[[2]string{b, a}] {
			return errors.New("judge schedule requires unique same-task pairs and blind packages")
		}
		matches[[2]string{a, b}], packages[pair.Package], runs[a], runs[b] = true, true, true, true
	}
	if plan.Anchor != "" && !runs[plan.Anchor] {
		return errors.New("rehearsal anchor is outside the scheduled runs")
	}
	for id, score := range plan.Scores {
		if !runs[id] || !probe.IsDigest(score) {
			return errors.New("invalid original score snapshot reference")
		}
	}
	seen := map[SourceRef]map[string]bool{}
	for _, review := range plan.Reviews {
		if !packages[review.Package] || !validReview(review) {
			return errors.New("invalid private grader review")
		}
		if seen[review.Source] == nil {
			seen[review.Source] = map[string]bool{}
		}
		if seen[review.Source][review.Package] {
			return errors.New("duplicate private grader review")
		}
		seen[review.Source][review.Package] = true
	}
	return nil
}

func label(value string) bool {
	return len(value) <= 128 && strings.TrimSpace(value) != "" && !strings.ContainsAny(value, "\r\n\x00")
}
