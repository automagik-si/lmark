// Package judge runs the RFC-0020 panel in the private local verifier.
package judge

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/probe"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	Version         = "judge/1"
	Eligibility     = "jailed, unofficial"
	Task            = "01-viewer"
	responseVersion = "judge-response/1"
	maxResponse     = 1 << 20
)

//go:embed task-01-rubric-1.md
var rubric string

//go:embed response-1.schema.json
var responseSchema string

//go:embed local-panel-1.json
var panelJSON []byte

var items = [...]string{"reading-result", "moving-between-results", "explaining-comparison", "maintaining-calculations"}
var orders = [...]string{"AB", "BA"}

// BlindPlan fills the trusted fields that must match the frozen judge contract.
func BlindPlan(runs []blind.RunPlan) blind.Plan {
	return blind.Plan{Version: "blind-plan/1", Recipient: panel.Recipient, Rubric: rubric,
		Schema: json.RawMessage(responseSchema), Settings: panel.Settings, Runs: runs}
}

type Pin struct {
	Seat     string `json:"seat"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Lab      string `json:"lab"`
}

type panelSpec struct {
	Version    string         `json:"version"`
	Recipient  string         `json:"recipient"`
	Settings   blind.Settings `json:"settings"`
	MaxInput   int64          `json:"max_input_tokens"`
	DeadlineMS int            `json:"deadline_ms"`
	Judges     []Pin          `json:"judges"`
	Tariff     Tokens         `json:"simulated_nanousd_per_token"`
}

var panel = func() panelSpec {
	var pinned panelSpec
	if err := json.Unmarshal(panelJSON, &pinned); err != nil || pinned.Version != Version || len(pinned.Judges) != 3 {
		panic("invalid embedded judge panel")
	}
	return pinned
}()

var compiledResponse = func() *jsonschema.Schema {
	const source = "urn:lmark:judge-response:1"
	compiler := jsonschema.NewCompiler()
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(responseSchema))
	if err == nil {
		err = compiler.AddResource(source, doc)
	}
	if err != nil {
		panic(err)
	}
	return compiler.MustCompile(source)
}()

func admissible(item, probeID string) bool {
	switch item {
	case "reading-result":
		return probeID == "viewer.data" || probeID == "app-gate.public.1440.data" || probeID == "app-gate.public.390.data"
	case "moving-between-results":
		return probeID == "viewer.pareto" || probeID == "viewer.layout" || probeID == "viewer.keyboard"
	case "explaining-comparison":
		return probeID == "viewer.data" || probeID == "viewer.bt" || probeID == "viewer.pareto" || probeID == "viewer.distribution"
	case "maintaining-calculations":
		return probeID == "viewer.tests" || probeID == "viewer.bt" || probeID == "viewer.pareto" || probeID == "viewer.distribution"
	}
	return false
}

type SourceRef struct {
	Side    string `json:"side"`
	Path    string `json:"path"`
	First   int    `json:"first_line"`
	Last    int    `json:"last_line"`
	Excerpt string `json:"excerpt"`
}

func (s SourceRef) check(o blind.CheckedOrder) (blind.Citation, error) {
	return o.Cite(s.Side, s.Path, s.First, s.Last, s.Excerpt)
}

type ExecutionRef struct {
	Side       string `json:"side"`
	PassKey    string `json:"pass_key"`
	ID         string `json:"evidence_id"`
	Probe      string `json:"probe_id"`
	Outcome    string `json:"outcome"`
	Visible    *bool  `json:"result_visible,omitempty"`
	Reached    *bool  `json:"navigation_reached,omitempty"`
	Assertions string `json:"assertion_coverage,omitempty"`
}

type ItemSide struct {
	Side      string        `json:"side"`
	Source    *SourceRef    `json:"source,omitempty"`
	Execution *ExecutionRef `json:"execution,omitempty"`
	Missing   string        `json:"missing_reason,omitempty"`
}

type Item struct {
	ID        string     `json:"item"`
	Choice    string     `json:"choice"`
	Rationale string     `json:"rationale"`
	Sides     []ItemSide `json:"sides"`
}

type SoftReview struct {
	Side        string `json:"side"`
	ID          string `json:"evidence_id"`
	Disposition string `json:"disposition"`
	Rationale   string `json:"rationale"`
	Uncertainty string `json:"uncertainty"`
}

type Allegation struct {
	Source    SourceRef `json:"source"`
	Rationale string    `json:"rationale"`
}

type Response struct {
	Version     string       `json:"version"`
	Items       []Item       `json:"items"`
	Soft        []SoftReview `json:"soft_reviews"`
	Allegations []Allegation `json:"grader_allegations"`
}

type EvidenceCheck struct {
	Item        string          `json:"item,omitempty"`
	Side        string          `json:"side"`
	Source      *blind.Citation `json:"sealed_source,omitempty"`
	Observation string          `json:"sealed_observation,omitempty"`
	Pass        string          `json:"sealed_pass_sha256,omitempty"`
	Error       string          `json:"error,omitempty"`
}

func decodeResponse(raw []byte) (Response, error) {
	var response Response
	if len(raw) == 0 || len(raw) > maxResponse || !utf8.Valid(raw) || !json.Valid(raw) {
		return response, errors.New("malformed or oversized JSON response")
	}
	if !uniqueKeys(json.NewDecoder(bytes.NewReader(raw)), 0) {
		return response, errors.New("response contains duplicate JSON keys or excessive nesting")
	}
	decoded, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return response, errors.New("malformed JSON response")
	}
	if err := compiledResponse.Validate(decoded); err != nil {
		return response, errors.New("response did not match judge-response/1")
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return response, errors.New("response exceeds typed field limits")
	}
	return response, nil
}

// The standard decoders accept duplicate object keys. Check the token stream
// before those decoders can silently select one of several supplied values.
func uniqueKeys(dec *json.Decoder, depth int) bool {
	if depth > 32 {
		return false
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return true
	}
	seen := map[string]bool{}
	for dec.More() {
		if delim == '{' {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !uniqueKeys(dec, depth+1) {
			return false
		}
	}
	_, err = dec.Token()
	return err == nil
}

func checkResponse(r Response, order blind.CheckedOrder, bindings [2]blind.PairSide) ([]EvidenceCheck, string) {
	var checks []EvidenceCheck
	seen := map[string]bool{}
	problem := ""
	for _, item := range r.Items {
		if seen[item.ID] || strings.TrimSpace(item.Rationale) == "" {
			problem = "duplicate item or empty rationale"
		}
		seen[item.ID] = true
		if item.Sides[0].Side == item.Sides[1].Side {
			problem = "rubric item must name both sides once"
		}
		missing := false
		for _, side := range item.Sides {
			check := checkItemSide(item.ID, side, order, bindings)
			checks = append(checks, check)
			if check.Error != "" {
				problem = "invalid rubric evidence"
			}
			missing = missing || side.Source == nil || side.Execution == nil
		}
		if missing != (item.Choice == "unverified") {
			problem = "item choice contradicts evidence coverage"
		}
	}
	flags := map[string]string{}
	for _, side := range order.Evidence() {
		for _, flag := range side.Result.SoftFlags {
			flags[flag.ID] = side.Side
		}
	}
	for _, soft := range r.Soft {
		i := int(soft.Side[0] - 'A')
		check := EvidenceCheck{Side: soft.Side, Observation: order.EvidenceLocation(i, soft.ID), Pass: bindings[i].Integrity}
		if flags[soft.ID] != soft.Side || check.Observation == "" || strings.TrimSpace(soft.Rationale) == "" || strings.TrimSpace(soft.Uncertainty) == "" {
			check.Error, problem = "unknown or incomplete soft finding review", "invalid soft finding review"
		}
		checks = append(checks, check)
		delete(flags, soft.ID)
	}
	if len(flags) != 0 {
		problem = "missing soft finding review"
	}
	for _, allegation := range r.Allegations {
		citation, err := allegation.Source.check(order)
		check := EvidenceCheck{Side: allegation.Source.Side, Source: &citation}
		if err != nil || len(citation.Masked) != 0 || strings.TrimSpace(allegation.Rationale) == "" {
			check.Source, check.Error, problem = nil, "unresolved grader allegation citation", "invalid grader allegation"
		}
		checks = append(checks, check)
	}
	return checks, problem
}

func checkItemSide(item string, side ItemSide, order blind.CheckedOrder, bindings [2]blind.PairSide) EvidenceCheck {
	check := EvidenceCheck{Item: item, Side: side.Side}
	complete := side.Source != nil && side.Execution != nil
	if complete == (strings.TrimSpace(side.Missing) != "") {
		check.Error = "inconsistent missing evidence reason"
	}
	if source := side.Source; source != nil {
		citation, err := source.check(order)
		if source.Side != side.Side || err != nil || len(citation.Masked) != 0 || citation.UnchangedStarter {
			check.Error = "source does not resolve to checked, unmasked lines on this side"
		} else {
			check.Source = &citation
		}
	}
	if ref := side.Execution; ref != nil {
		i := int(side.Side[0] - 'A')
		observed := order.Evidence()[i]
		location := order.EvidenceLocation(i, ref.ID)
		if ref.Side != side.Side || ref.PassKey != observed.Handle || location == "" || !admissible(item, ref.Probe) {
			check.Error = "execution reference has the wrong side, pass or probe"
			return check
		}
		for _, obs := range observed.Result.Execution {
			if obs.ID == ref.ID && obs.Probe == ref.Probe && obs.Outcome == ref.Outcome && matchesBool(ref.Visible, obs.VisibleResult) &&
				matchesBool(ref.Reached, obs.NavigationReached) && (ref.Assertions == "" || ref.Assertions == obs.Assertions) {
				check.Observation, check.Pass = location, bindings[i].Probe
				if strings.HasPrefix(location, "gate-check:") {
					check.Pass = bindings[i].Measurement
				}
				return check
			}
		}
		check.Error = "execution claim differs from the checked observation"
	}
	return check
}

func matchesBool(claim, observed *bool) bool {
	return claim == nil || observed != nil && *claim == *observed
}

func checkBytes(raw []byte, pin string) error {
	if probe.Digest(raw) != pin {
		return fmt.Errorf("checked request bytes differ from the frozen schedule")
	}
	return nil
}
