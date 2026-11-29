package stability

import (
	"fmt"
	"slices"
	"time"

	"automagik.si/lmark/internal/verdict"
)

const (
	soakWindow  = 2 * time.Hour
	minCoverage = soakWindow / 2
)

type Soak struct {
	ModelLength    *int64            `json:"model_length"`
	MinimumPrompt  *int64            `json:"minimum_prompt_tokens"`
	HighPrompt     *int64            `json:"high_prompt_tokens"`
	WindowSeconds  float64           `json:"window_s"`
	MinimumSeconds float64           `json:"minimum_coverage_s"`
	WindowStart    *time.Time        `json:"window_start"`
	WindowEnd      *time.Time        `json:"window_end"`
	WindowObserved bool              `json:"window_observed"`
	Coverage       *float64          `json:"coverage_s"`
	ReachedHigh    bool              `json:"reached_high_prompt"`
	RequestCount   *int64            `json:"request_count"`
	RequestSource  string            `json:"request_source,omitempty"`
	Requests       []verdict.Request `json:"requests"`
}

type interval struct {
	start, end time.Time
	high       bool
}

func measureSoak(plan SoakPlan, r verdict.Record) (Soak, verdict.Guard) {
	s := Soak{
		ModelLength: r.Serving.ModelLength, WindowSeconds: soakWindow.Seconds(), MinimumSeconds: minCoverage.Seconds(),
		RequestCount: r.Telemetry.Requests.Count, Requests: r.Telemetry.Requests.Items,
		RequestSource: r.Telemetry.Sources["requests"],
	}
	unknown := func(reason string) (Soak, verdict.Guard) { return s, verdict.Unknown("soak", reason) }
	if s.ModelLength == nil || *s.ModelLength <= 0 {
		return unknown("soak has no measured configured model length")
	}
	// Subtracting the truncated complement gives the integer ceiling without overflow.
	length := *s.ModelLength
	minPrompt, highPrompt := length-length/4, length-length/10
	s.MinimumPrompt, s.HighPrompt = &minPrompt, &highPrompt
	if r.Times.Start == nil || r.Times.End == nil || s.RequestCount == nil || s.Requests == nil ||
		*s.RequestCount != int64(len(s.Requests)) {
		return unknown("soak is missing a timed run or a complete request ledger")
	}

	var qualified []interval
	var missing []int
	for i, req := range s.Requests {
		if req.Prompt == nil || *req.Prompt < 0 {
			missing = append(missing, i+1)
			continue
		}
		if *req.Prompt < minPrompt || *req.Prompt > length {
			continue
		}
		if req.Start == nil || req.End == nil || !req.End.After(*req.Start) ||
			req.Start.Before(*r.Times.Start) || req.End.After(*r.Times.End) {
			missing = append(missing, i+1)
			continue
		}
		qualified = append(qualified, interval{*req.Start, *req.End, *req.Prompt >= highPrompt})
	}
	coverage := 0.0
	s.Coverage = &coverage
	if len(qualified) > 0 {
		slices.SortFunc(qualified, func(a, b interval) int { return a.start.Compare(b.start) })
		first := qualified[0].start
		end := first.Add(soakWindow)
		s.WindowStart, s.WindowEnd = &first, &end
		s.WindowObserved = !r.Times.End.Before(end)
		covered, high := coveredBy(qualified, first, end)
		coverage, s.ReachedHigh = covered.Seconds(), high
	}
	prompt := verdict.Object(r.Data["prompt"])
	harness := verdict.Object(r.Data["harness"])
	switch {
	case plan.PromptSHA256 != "" && prompt["source_sha256"] != plan.PromptSHA256:
		return unknown("soak does not verify its declared prompt hash")
	case plan.Profile != "" && harness["profile_template"] != plan.Profile:
		return unknown("soak does not verify its declared profile template")
	case r.Usage.ToolCalls == nil || *r.Usage.ToolCalls <= 0:
		return unknown("soak lacks evidence of real tool use")
	case len(missing) > 0:
		return unknown(fmt.Sprintf("missing usable prompt counts or intervals for requests %v", missing))
	case s.WindowStart == nil:
		return unknown("soak has no qualifying request")
	case !s.WindowObserved:
		return unknown("soak ended before the two-hour observation window closed")
	case coverage < minCoverage.Seconds():
		return unknown("qualifying requests covered less than 3600 s")
	case !s.ReachedHigh:
		return unknown("no request in the window reached 90% of model length")
	default:
		return s, verdict.Check("soak", true, "")
	}
}

// coveredBy unions the eligible in-flight intervals inside the observation window.
func coveredBy(sorted []interval, first, end time.Time) (time.Duration, bool) {
	var covered time.Duration
	var high bool
	cursor := first
	for _, r := range sorted {
		if !r.start.Before(end) {
			break
		}
		high = high || r.high
		start := r.start
		if start.Before(cursor) {
			start = cursor
		}
		stop := r.end
		if stop.After(end) {
			stop = end
		}
		if stop.After(start) {
			covered += stop.Sub(start)
			cursor = stop
		}
	}
	return covered, high
}
