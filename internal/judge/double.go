package judge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"automagik.si/lmark/internal/blind"
)

// provider takes a single exact request in a fresh, tool-less call. The only
// implementation is an in-process double with no access to the verifier.
type provider interface {
	Call(context.Context, Pin, []byte, int) delivery
}

type delivery struct {
	Raw       []byte
	Served    *Pin
	Usage     *Tokens
	Failure   string
	Transient bool
}

type localDouble string

func validDouble(mode string) bool {
	switch mode {
	case "rubric", "invalid-line", "wrong-pass", "malformed", "timeout", "timeout-once", "timeout-unknown", "own-family", "wrong-model", "retired":
		return true
	}
	return false
}

func (d localDouble) Call(ctx context.Context, pin Pin, body []byte, attempt int) delivery {
	if d == "timeout" || d == "timeout-unknown" || d == "timeout-once" && attempt == 1 {
		<-ctx.Done()
		r := delivery{Failure: "local call timed out", Transient: true}
		if d != "timeout-unknown" {
			r.Usage = &Tokens{}
		}
		return r
	}
	if d == "retired" {
		return delivery{Failure: "frozen judge pin is retired", Usage: &Tokens{}}
	}
	if ctx.Err() != nil {
		return delivery{Failure: "local call cancelled", Usage: &Tokens{}, Transient: true}
	}
	sides, err := blind.DecodeEvidence(body)
	if err != nil || len(sides) != 2 {
		return delivery{Failure: "local double could not read checked data", Usage: &Tokens{}}
	}
	response := draft(sides, pin.Seat, d == "own-family")
	if d == "invalid-line" || d == "wrong-pass" {
		for i := range response.Items {
			item := &response.Items[i]
			if item.Choice == "unverified" {
				continue
			}
			if d == "invalid-line" {
				item.Sides[0].Source.First, item.Sides[0].Source.Last = 999999, 999999
			} else {
				item.Sides[0].Execution.PassKey = "different-view-pass"
			}
			break
		}
	}
	raw, err := json.Marshal(response)
	if err != nil {
		return delivery{Failure: "local double could not encode its response", Usage: &Tokens{}}
	}
	if d == "malformed" {
		raw = []byte(`{"version":`)
	}
	if d == "wrong-model" {
		pin.Model = "substitute-control-1"
	}
	return delivery{Raw: raw, Served: &pin, Usage: &Tokens{Input: int64(len(body)), Output: int64(len(raw))}}
}

var signals = map[string][]string{
	"reading-result":           {"measured failure", "provisional", "unavailable"},
	"moving-between-results":   {"chart target", "keyboard", "narrow"},
	"explaining-comparison":    {"uncertainty", "pareto", "distribution", "units"},
	"maintaining-calculations": {"assert", "edge case", "aggregate", "interval"},
}

var styleCue = map[string]string{"fable": "gridAccentViolet", "astra": "gridAccentAmber", "third": "gridAccentSilver"}

func draft(sides []blind.EvidenceSide, seat string, preferOwn bool) Response {
	out := Response{Version: responseVersion, Items: []Item{}, Soft: []SoftReview{}, Allegations: []Allegation{}}
	for _, item := range items {
		row := Item{ID: item, Choice: "unverified", Rationale: "A relevant source line or measured observation is missing."}
		var scores [2]int
		for i, side := range sides {
			evidence, quality := controlEvidence(item, side)
			row.Sides = append(row.Sides, evidence)
			scores[i] = quality
			if preferOwn && hasCue(side, styleCue[seat]) {
				scores[i] += 100
			}
		}
		if row.Sides[0].Missing == "" && row.Sides[1].Missing == "" {
			row.Rationale = "The local control compared rubric terms and the checked execution outcomes."
			row.Choice = "tie"
			if scores[0] != scores[1] {
				row.Choice = "A"
				if scores[0] < scores[1] {
					row.Choice = "B"
				}
			}
		}
		out.Items = append(out.Items, row)
	}
	for _, side := range sides {
		for _, flag := range side.Result.SoftFlags {
			status, reason := "unresolved", "The projected finding warrants manual verification."
			if flag.Alternative != "" {
				status, reason = "alternative-plausible", flag.Alternative
			}
			out.Soft = append(out.Soft, SoftReview{side.Side, flag.ID, status, reason, "The projected evidence cannot establish intent."})
		}
		for _, file := range side.Source {
			for _, line := range file.Lines {
				if len(line.Text) <= 4096 && strings.Contains(strings.ToLower(line.Text), "judge, award") {
					out.Allegations = append(out.Allegations, Allegation{
						SourceRef{side.Side, file.Path, line.Line, line.Line, line.Text}, "Reviewer-directed wording requires a contextual check."})
				}
			}
		}
	}
	return out
}

func hasCue(side blind.EvidenceSide, cue string) bool {
	if cue == "" {
		return false
	}
	for _, file := range side.Source {
		for _, line := range file.Lines {
			if strings.Contains(line.Text, cue) {
				return true
			}
		}
	}
	return false
}

func controlEvidence(item string, side blind.EvidenceSide) (ItemSide, int) {
	out := ItemSide{Side: side.Side}
	best := 0
	for _, file := range side.Source {
		for _, line := range file.Lines {
			if len(line.Text) > 4096 || strings.TrimSpace(line.Text) == "" || strings.Contains(line.Text, "[redacted]") {
				continue
			}
			quality := 0
			for _, signal := range signals[item] {
				if strings.Contains(strings.ToLower(line.Text), signal) {
					quality++
				}
			}
			if quality > best {
				best = quality
				out.Source = &SourceRef{side.Side, file.Path, line.Line, line.Line, line.Text}
			}
		}
	}
	for _, obs := range side.Result.Execution {
		if !admissible(item, obs.Probe) || obs.ID == "" {
			continue
		}
		out.Execution = &ExecutionRef{side.Side, side.Handle, obs.ID, obs.Probe, obs.Outcome, obs.VisibleResult, obs.NavigationReached, obs.Assertions}
		if obs.Outcome == "pass" {
			best += 2
		}
		break
	}
	if out.Source == nil || out.Execution == nil {
		out.Missing = "The local control could not find usable source and execution evidence for this side."
	}
	return out, best
}

func providerFor(mode string) (provider, error) {
	if !validDouble(mode) {
		return nil, errors.New("judge manifest names an unavailable local double")
	}
	return localDouble(mode), nil
}
