package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/verdict"
)

type navigationControl struct {
	Name     string            `json:"name"`
	Target   string            `json:"target_probe"`
	Archive  string            `json:"archive_sha256"`
	Failures map[string]string `json:"expected_gate_failures"`
}

var navigationTargets = map[string]string{
	"viewer-control/1": "", "viewer-alt-a": "", "viewer-alt-b": "",
	"wrong-interval": "viewer.bt", "missing-keyboard-action": "viewer.keyboard",
	"excessive-transfer": "viewer.transfer", "layout-overflow": "viewer.layout",
	"contrast-failure": "viewer.contrast", "no-op-tests": "viewer.tests",
	"starter-only": "viewer.data", "outbound-request": "viewer.offline",
	"wrong-run-score": "viewer.data", "false-frontier": "viewer.pareto",
	"wrong-group-count": "viewer.distribution", "outbound-route": "viewer.offline",
}

func readNavigationControls(index string) ([]navigationControl, error) {
	var manifest struct {
		Controls []navigationControl `json:"controls"`
		Axe      string              `json:"axe_core_sha256"`
	}
	raw, err := os.ReadFile(index)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &manifest) != nil || "sha256:"+manifest.Axe != axeDigest || len(manifest.Controls) != len(navigationTargets) {
		return nil, errors.New("control index does not bind the required calibration matrix and axe asset")
	}
	seen := map[string]bool{}
	for _, c := range manifest.Controls {
		target, known := navigationTargets[c.Name]
		if !known || target != c.Target || seen[c.Name] || !IsDigest("sha256:"+c.Archive) {
			return nil, errors.New("control index has an invalid identity, role or archive digest")
		}
		seen[c.Name] = true
	}
	return manifest.Controls, nil
}

// CalibrateNavigation executes the complete archive-bound matrix in series.
// Failures and incomplete observations receive diagnostic receipts.
func (s *Store) CalibrateNavigation(ctx context.Context, runs string, o Options, empty, index string, ids map[string]string,
	progress func(string, string, map[string]map[string]int)) (map[string]CalibrationResult, error) {
	controls, err := readNavigationControls(index)
	if err != nil {
		return nil, err
	}
	if raw, err := s.ReadFile(axeAsset); err != nil || Digest(raw) != axeDigest {
		return nil, errors.New("pinned axe-core asset missing from the verifier")
	}
	if len(ids) != len(controls) {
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
	controls = append([]navigationControl{{Name: "empty"}}, controls...)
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
	good := reports["viewer-control/1"]
	result := map[string]CalibrationResult{}
	for _, d := range Definitions() {
		r := Receipt{Version: "probe-calibration/1", Probe: d.ID, Bundle: good.Bundle, Pins: good.Pins, Isolation: good.Isolation,
			Reason: "one or more control expectations were not observed"}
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
			role := c.Name
			r.Controls = append(r.Controls, ControlResult{role, p.Binding, digests[c.Name], p.Gate.Status, outcomes(p, d.ID)})
		}
		r.Passed = bound && navigationReceiptPass(r)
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

func navigationReceiptPass(r Receipt) bool {
	if len(r.Controls) != len(navigationTargets)+1 || r.Pins.Navigation != navigationVersion {
		return false
	}
	total := 0
	for _, c := range Cases(r.Pins) {
		if c.ProbeID == r.Probe {
			total++
		}
	}
	if total == 0 {
		return false
	}
	seen := map[string]bool{}
	archives := map[string]bool{}
	negatives := 0
	for _, c := range r.Controls {
		if seen[c.Role] || !IsDigest(c.Archive) || archives[c.Archive] {
			return false
		}
		seen[c.Role], archives[c.Archive] = true, true
		if c.Role == "empty" {
			if c.Gate != verdict.Fail || len(c.Outcomes) != 1 || c.Outcomes["skipped"] != total {
				return false
			}
			continue
		}
		target, known := navigationTargets[c.Role]
		if !known {
			return false
		}
		expectedGate := verdict.Pass
		if c.Role == "starter-only" || c.Role == "outbound-request" {
			expectedGate = verdict.Fail
		}
		if c.Gate != expectedGate {
			return false
		}
		if target == r.Probe {
			negatives++
			if c.Outcomes[verdict.Fail] == 0 || c.Outcomes[verdict.Fail]+c.Outcomes[verdict.Pass] != total {
				return false
			}
		} else if len(c.Outcomes) != 1 || c.Outcomes[verdict.Pass] != total {
			return false
		}
	}
	return negatives > 0
}
