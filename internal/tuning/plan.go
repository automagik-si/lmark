// Package tuning evaluates a predeclared RFC-0009 experiment over sealed run records.
package tuning

import (
	"fmt"
	"slices"
	"strings"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/verdict"
	"automagik.si/lmark/schemas"
)

const (
	Baseline  = "baseline"
	Candidate = "candidate"
)

type Plan struct {
	ID                 string            `json:"id"`
	Field              string            `json:"field"`
	Baseline           any               `json:"baseline"`
	Candidate          any               `json:"candidate"`
	Class              string            `json:"class"`
	AttemptBudget      int               `json:"attempt_budget"`
	Order              []string          `json:"order"`
	CachePolicy        string            `json:"cache_policy"`
	WarmupPolicy       string            `json:"warmup_policy"`
	ExpectedBottleneck string            `json:"expected_bottleneck,omitempty"`
	BudgetRationale    string            `json:"budget_rationale,omitempty"`
	SeriesIDs          map[string]string `json:"series_ids,omitempty"`
	RestartApprovals   []RestartApproval `json:"restart_approvals"`
	Attempts           []Attempt         `json:"attempts"`
}

type RestartApproval struct {
	BeforeSlot   int    `json:"before_slot"`
	Approval     string `json:"approval"`
	IdleEvidence string `json:"idle_evidence"`
}

type Attempt struct {
	Arm   string `json:"arm"`
	RunID string `json:"run_id"`
}

func Class(field string) string {
	if !strings.HasPrefix(field, "harness.") &&
		slices.Contains(keys.ServingOutputIdentical, strings.TrimPrefix(field, "serving.")) {
		return "output-identical"
	}
	return "output-changing"
}

func validatePlan(p Plan) error {
	if p.Class != Class(p.Field) {
		return fmt.Errorf("field %q requires class %q", p.Field, Class(p.Field))
	}
	if equal(p.Baseline, p.Candidate) {
		return fmt.Errorf("baseline and candidate must declare different values")
	}
	count := map[string]int{}
	for _, arm := range p.Order {
		count[arm]++
	}
	if len(count) != 2 || count[Baseline] != p.AttemptBudget || count[Candidate] != p.AttemptBudget {
		return fmt.Errorf("order must contain exactly %d slots per arm", p.AttemptBudget)
	}
	seen := map[int]bool{}
	for _, a := range p.RestartApprovals {
		i := a.BeforeSlot - 1
		if i < 1 || i >= len(p.Order) || p.Order[i] == p.Order[i-1] || seen[i] {
			return fmt.Errorf("restart approval before slot %d must name a unique arm boundary", a.BeforeSlot)
		}
		// Each arm must be intact on its own engine instance after a planned restart.
		if slices.Contains(p.Order[:i], p.Order[i]) || slices.Contains(p.Order[i:], p.Order[i-1]) {
			return fmt.Errorf("a planned restart must fall between intact arms")
		}
		if p.SeriesIDs[Baseline] == "" || p.SeriesIDs[Candidate] == "" || p.SeriesIDs[Baseline] == p.SeriesIDs[Candidate] {
			return fmt.Errorf("a planned restart requires distinct series ids for both arms")
		}
		seen[i] = true
	}
	return nil
}

func equal(a, b any) bool {
	ak, aerr := jcs.SHA256Key(a)
	bk, berr := jcs.SHA256Key(b)
	return aerr == nil && berr == nil && ak == bk
}

func ReadPlan(path string) (Plan, error) {
	p, err := verdict.ReadPlan[Plan](path, schemas.ExperimentPlan1)
	if err != nil {
		return Plan{}, err
	}
	return p, validatePlan(p)
}
