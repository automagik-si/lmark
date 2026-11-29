// Package stability evaluates a declared RFC-0010 series over sealed run records.
package stability

import (
	"fmt"
	"time"

	"automagik.si/lmark/internal/verdict"
	"automagik.si/lmark/schemas"
)

type Plan struct {
	ID             string             `json:"id"`
	Configuration  verdict.ConfigKeys `json:"configuration"`
	N              int                `json:"n"`
	Runs           []string           `json:"runs"`
	Soak           SoakPlan           `json:"soak"`
	StartedAt      *time.Time         `json:"started_at,omitempty"`
	EngineInstance string             `json:"engine_instance,omitempty"`
	Operator       string             `json:"operator,omitempty"`
	Purpose        string             `json:"purpose,omitempty"`
	CachePolicy    string             `json:"cache_policy,omitempty"`
	WarmupPolicy   string             `json:"warmup_policy,omitempty"`
	Gaps           []Gap              `json:"gaps,omitempty"`
}

type SoakPlan struct {
	Workload        string `json:"workload"`
	RunID           string `json:"run_id,omitempty"`
	PromptSHA256    string `json:"prompt_sha256,omitempty"`
	WorkspaceSHA256 string `json:"workspace_sha256,omitempty"`
	Profile         string `json:"profile,omitempty"`
	InitialContext  *int64 `json:"initial_context_tokens,omitempty"`
}

type Gap struct {
	BeforeRun string         `json:"before_run"`
	Start     time.Time      `json:"start"`
	End       time.Time      `json:"end"`
	Engine    string         `json:"engine_instance"`
	Exclusive *bool          `json:"exclusive"`
	Events    verdict.Events `json:"events"`
	Evidence  string         `json:"evidence"`
}

func ReadPlan(path string) (Plan, error) {
	p, err := verdict.ReadPlan[Plan](path, schemas.StabilitySeries1)
	if err != nil {
		return Plan{}, err
	}
	return p, validatePlan(p)
}

func validatePlan(p Plan) error {
	if p.N < 3 {
		return fmt.Errorf("a series must declare at least three runs")
	}
	seen := map[string]bool{}
	for _, id := range p.Runs {
		if seen[id] {
			return fmt.Errorf("duplicate series run %s", id)
		}
		seen[id] = true
	}
	if p.Soak.RunID != "" {
		if seen[p.Soak.RunID] {
			return fmt.Errorf("soak run must be separate from the declared block")
		}
		seen[p.Soak.RunID] = true
	}
	gaps := map[string]bool{}
	for _, gap := range p.Gaps {
		if !seen[gap.BeforeRun] || gaps[gap.BeforeRun] || !gap.End.After(gap.Start) {
			return fmt.Errorf("invalid or duplicate gap before %s", gap.BeforeRun)
		}
		gaps[gap.BeforeRun] = true
	}
	return nil
}
