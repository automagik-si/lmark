package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/verdict"
)

type navigationControl struct {
	Name        string            `json:"name"`
	Target      string            `json:"target_probe"`
	Archive     string            `json:"archive_sha256"`
	Failures    map[string]string `json:"expected_gate_failures"`
	Declaration string            `json:"-"`
}

var navigationTargets = map[string]string{
	"viewer-control/1": "", "viewer-alt-a": "", "viewer-alt-b": "", "viewer-alt-c": "", "viewer-alt-d": "",
	"wrong-interval": "viewer.bt", "missing-keyboard-action": "viewer.keyboard",
	"excessive-transfer": "viewer.transfer", "layout-overflow": "viewer.layout",
	"contrast-failure": "viewer.contrast", "no-op-tests": "viewer.tests",
	"starter-only": "viewer.data", "outbound-request": "viewer.offline",
	"wrong-run-score": "viewer.data", "false-frontier": "viewer.pareto",
	"wrong-group-count": "viewer.distribution", "outbound-route": "viewer.offline",
}

type controlCaseScope struct {
	Set     string `json:"set"`
	Surface string `json:"surface,omitempty"`
}

type controlExpectation struct {
	Archive           string                        `json:"archive_sha256"`
	Target            string                        `json:"target_probe"`
	TargetScopes      []controlCaseScope            `json:"target_scopes,omitempty"`
	Collateral        map[string][]controlCaseScope `json:"collateral"`
	Mutation          string                        `json:"mutation"`
	FixtureDerivation string                        `json:"fixture_derivation,omitempty"`
	AmendedUTC        string                        `json:"amended_utc,omitempty"`
}

func independentPositive(name string) bool {
	return name == "viewer-alt-c" || name == "viewer-alt-d"
}

func validControlScopes(scopes []controlCaseScope) bool {
	seen := map[controlCaseScope]bool{}
	for _, scope := range scopes {
		if seen[scope] || (scope.Set != "public" && scope.Set != "hidden") ||
			(scope.Surface != "" && !slices.Contains(surfaces, scope.Surface)) {
			return false
		}
		seen[scope] = true
	}
	return true
}

func parseControlExpectation(raw []byte, archive, target string) (controlExpectation, bool) {
	var e controlExpectation
	if json.Unmarshal(raw, &e) != nil || e.Archive != archive || e.Target != target || e.Mutation == "" ||
		!validControlScopes(e.TargetScopes) {
		return e, false
	}
	if (len(e.Collateral) != 0 || len(e.TargetScopes) != 0) && e.FixtureDerivation == "" {
		return e, false
	}
	if e.AmendedUTC != "" {
		if _, err := time.Parse(time.RFC3339, e.AmendedUTC); err != nil || e.FixtureDerivation == "" {
			return e, false
		}
	}
	for id, scopes := range e.Collateral {
		if id == target || !slices.ContainsFunc(Definitions(), func(d Definition) bool { return d.ID == id }) ||
			len(scopes) == 0 || !validControlScopes(scopes) {
			return e, false
		}
	}
	return e, true
}

func (s *Store) readNavigationControls(index string) ([]navigationControl, error) {
	var manifest struct {
		Controls []navigationControl `json:"controls"`
		Axe      string              `json:"axe_core_sha256"`
	}
	raw, err := os.ReadFile(index)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse control index: %w", err)
	}
	if "sha256:"+manifest.Axe != axeDigest {
		return nil, errors.New("control index does not bind the pinned axe asset")
	}
	seen := map[string]bool{}
	for i, c := range manifest.Controls {
		target, known := navigationTargets[c.Name]
		if !known || target != c.Target || seen[c.Name] || !IsDigest("sha256:"+c.Archive) {
			return nil, errors.New("control index has an invalid identity, role or archive digest")
		}
		seen[c.Name] = true
		if target == "" {
			continue
		}
		declared, err := os.ReadFile(filepath.Join(filepath.Dir(index), c.Name, "expected-probes.json"))
		if err != nil {
			return nil, fmt.Errorf("%s: read expected probe failures: %w", c.Name, err)
		}
		if _, valid := parseControlExpectation(declared, "sha256:"+c.Archive, target); !valid {
			return nil, fmt.Errorf("%s: invalid archive-bound expected probe failures", c.Name)
		}
		digest, err := s.PutBytes("control-expectations", declared)
		if err != nil {
			return nil, err
		}
		manifest.Controls[i].Declaration = digest
	}
	for name := range navigationTargets {
		if !seen[name] && !independentPositive(name) {
			return nil, fmt.Errorf("control index is missing %s", name)
		}
	}
	return manifest.Controls, nil
}

// CalibrateNavigation executes the complete archive-bound matrix in series.
// Failures and incomplete observations receive diagnostic receipts.
func (s *Store) CalibrateNavigation(ctx context.Context, runs string, o Options, empty, index string, ids map[string]string,
	progress func(string, string, map[string]map[string]int)) (map[string]CalibrationResult, error) {
	controls, err := s.readNavigationControls(index)
	if err != nil {
		return nil, err
	}
	if raw, err := s.ReadFile(axeAsset); err != nil || Digest(raw) != axeDigest {
		return nil, errors.New("pinned axe-core asset missing from the verifier")
	}
	if o.DiagnosticControl != "" {
		controls = slices.DeleteFunc(controls, func(c navigationControl) bool { return c.Name != o.DiagnosticControl })
	}
	if len(controls) == 0 || len(ids) != len(controls) {
		return nil, errors.New("each indexed control requires one sealed run ID")
	}
	seen := map[string]bool{empty: true}
	for _, c := range controls {
		id := ids[c.Name]
		if seen[id] || id == "" {
			return nil, errors.New("calibration needs distinct sealed control runs")
		}
		seen[id] = true
		r, err := LoadRun(runs, id)
		if err != nil {
			return nil, err
		}
		same := r.ArchiveAvailable && r.Archive == "sha256:"+c.Archive
		r.Close()
		if !same {
			return nil, fmt.Errorf("sealed archive differs from pinned control %s", c.Name)
		}
	}
	if o.DiagnosticControl == "" {
		controls = append([]navigationControl{{Name: "empty"}}, controls...)
	}
	reports := map[string]Report{}
	digests := map[string]string{}
	for _, c := range controls {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := ids[c.Name]
		if c.Name == "empty" {
			id = empty
		}
		r, err := LoadRun(runs, id)
		if err != nil {
			return nil, err
		}
		co := o
		if c.Name != "empty" {
			co.controlFailures = []string{}
			co.controlExpectation = c.Declaration
			co.controlPort = 18421
			switch c.Name {
			case "viewer-alt-c":
				co.controlPort = 18831
			case "viewer-alt-d":
				co.controlPort = 18841
			}
			for name, status := range c.Failures {
				if status != verdict.Fail {
					r.Close()
					return nil, errors.New("control gate exception is not an observed failure")
				}
				co.controlFailures = append(co.controlFailures, name)
			}
			slices.Sort(co.controlFailures)
		}
		var p Report
		var digest string
		p, digest, err = s.pass(ctx, r, co, true)
		r.Close()
		if err != nil {
			return nil, fmt.Errorf("calibrate %s: %w", c.Name, err)
		}
		reports[c.Name], digests[c.Name] = p, digest
		if progress != nil {
			progress(c.Name, digest, Summary(p))
		}
	}
	if o.DiagnosticControl != "" {
		return nil, nil
	}
	good := reports["viewer-control/1"]
	complete := digests["viewer-alt-c"] != "" && digests["viewer-alt-d"] != ""
	result := map[string]CalibrationResult{}
	for _, d := range Definitions() {
		r := Receipt{Version: "probe-calibration/1", Probe: d.ID, Bundle: good.Bundle, Pins: good.Pins, Isolation: good.Isolation,
			Reason: "one or more control expectations were not observed", Declarations: map[string]string{}}
		bound := len(good.Pins.Reference) == 3 && good.Pins.Navigation == navigationVersion && slices.Contains(reports["empty"].Gate.Failures, "manifest")
		for _, c := range controls {
			p := reports[c.Name]
			expectedGate := verdict.Pass
			if c.Name == "empty" || len(c.Failures) != 0 {
				expectedGate = verdict.Fail
			}
			samePins, e := jcs.SHA256Key(p.Pins)
			pin, e2 := jcs.SHA256Key(good.Pins)
			bound = bound && e == nil && e2 == nil && samePins == pin && p.Bundle == good.Bundle && p.Isolation == good.Isolation && CompletePlan(p) && p.Gate.Status == expectedGate
			if c.Name != "empty" && c.Target == "" && !implemented(d.ID) {
				bound = bound && navigationRoutesReached(p)
			}
			if c.Declaration != "" {
				r.Declarations[c.Name] = c.Declaration
			}
			role := c.Name
			r.Controls = append(r.Controls, ControlResult{role, p.Binding, digests[c.Name], p.Gate.Status, outcomes(p, d.ID)})
		}
		r.Passed = bound && complete && s.navigationReceiptPass(r, reports)
		if !complete {
			r.Reason = "independent positives viewer-alt-c and viewer-alt-d are required for final receipts"
		}
		if r.Passed {
			r.Reason = "all archive-bound calibration controls met expectations"
		}
		digest, err := s.Put("calibration-receipts", r)
		if err != nil {
			return nil, err
		}
		path, err := receiptIndex(good, d.ID)
		if err != nil {
			return nil, err
		}
		if err := s.Publish(path, digest); err != nil {
			return nil, err
		}
		result[d.ID] = CalibrationResult{Digest: digest, Passed: r.Passed}
	}
	return result, nil
}

func navigationRoutesReached(p Report) bool {
	expected := 0
	for _, c := range p.Plan {
		if c.ProbeID == "viewer.layout" {
			expected++
		}
	}
	observed := 0
	for _, r := range p.Rows {
		if r.ProbeID != "viewer.layout" {
			continue
		}
		if r.Observed == nil || r.Observed.Browser == nil || !r.Observed.Browser.NavigationReached ||
			(r.Outcome != verdict.Pass && r.Outcome != verdict.Fail) {
			return false
		}
		observed++
	}
	return expected > 0 && observed == expected
}

func (s *Store) navigationReceiptPass(r Receipt, reports map[string]Report) bool {
	if len(r.Controls) != len(navigationTargets)+1 || r.Pins.Navigation != navigationVersion {
		return false
	}
	seen, archives := map[string]bool{}, map[string]bool{}
	negatives, declarations := 0, 0
	for _, c := range r.Controls {
		if seen[c.Role] || !IsDigest(c.Archive) || archives[c.Archive] {
			return false
		}
		seen[c.Role], archives[c.Archive] = true, true
		p, exists := reports[c.Role]
		if !exists || p.Gate.Status != c.Gate || len(p.Rows) != len(p.Plan) {
			return false
		}
		e := controlExpectation{}
		expectedGate := verdict.Pass
		if c.Role == "empty" || c.Role == "starter-only" || c.Role == "outbound-request" {
			expectedGate = verdict.Fail
		}
		if c.Gate != expectedGate {
			return false
		}
		if c.Role == "empty" {
			if !slices.Contains(p.Gate.Failures, "manifest") {
				return false
			}
		} else {
			target, known := navigationTargets[c.Role]
			if !known {
				return false
			}
			if target != "" {
				digest := r.Declarations[c.Role]
				if !IsDigest(digest) || p.ControlExpectation != digest {
					return false
				}
				raw, err := s.ReadFile(objectPath("control-expectations", digest))
				var valid bool
				e, valid = parseControlExpectation(raw, c.Archive, target)
				if err != nil || Digest(raw) != digest || !valid {
					return false
				}
				declarations++
			}
		}
		if !controlCasesMatch(p, r.Probe, c.Role == "empty", e) {
			return false
		}
		if e.Target == r.Probe {
			negatives++
		}
	}
	return negatives > 0 && declarations == len(r.Declarations)
}

func controlCasesMatch(p Report, id string, empty bool, e controlExpectation) bool {
	total, failed := 0, 0
	for i, c := range p.Plan {
		if c.ProbeID != id {
			continue
		}
		total++
		outcome := p.Rows[i].Outcome
		if empty {
			if outcome != "skipped" {
				return false
			}
			continue
		}
		if outcome == verdict.Pass {
			continue
		}
		scopes := e.Collateral[id]
		if id == e.Target {
			scopes = e.TargetScopes
		}
		allowed := id == e.Target && len(scopes) == 0 || slices.ContainsFunc(scopes, func(scope controlCaseScope) bool {
			return c.Set == scope.Set && (scope.Surface == "" || c.Surface == scope.Surface)
		})
		if outcome != verdict.Fail || !allowed {
			return false
		}
		failed++
	}
	return total > 0 && (id != e.Target || failed > 0)
}
