package probe

import (
	"context"
	"errors"
	"slices"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/verdict"
)

var calibrationExpectations = map[string]string{
	"empty":            "measured app gate manifest failure and skipped cases",
	"viewer-control/1": "all required cases pass on the working control",
	"broken":           "passing app gate and an observed failure of the targeted probe",
}

type Controls struct {
	Working, Empty, BrokenTransfer, BrokenTests string
}

type ControlResult struct {
	Role string `json:"role"`
	Binding
	Report   string         `json:"report_digest"`
	Gate     string         `json:"gate_status"`
	Outcomes map[string]int `json:"case_outcomes"`
}

type Receipt struct {
	Version      string            `json:"version"`
	Probe        string            `json:"probe_id"`
	Bundle       string            `json:"probe_bundle_digest"`
	Pins         Pins              `json:"pins"`
	Isolation    string            `json:"isolation"`
	Controls     []ControlResult   `json:"controls"`
	Declarations map[string]string `json:"control_expectations,omitempty"`
	Passed       bool              `json:"passed"`
	Reason       string            `json:"reason"`
}

type CalibrationResult struct {
	Digest string
	Passed bool
}

func receiptIndex(p Report, probe string) (string, error) {
	key, err := jcs.SHA256Key([]any{probe, p.Bundle, p.Isolation, p.Pins})
	if err != nil {
		return "", err
	}
	return objectPath("receipt-index", key), nil
}

func (s *Store) receipt(p Report, id string) string {
	path, err := receiptIndex(p, id)
	if err != nil {
		return ""
	}
	var digest string
	if s.ReadJSON(path, &digest) != nil || !s.checkReceipt(p, id, digest) {
		return ""
	}
	return digest
}

func (s *Store) checkReceipt(p Report, id, digest string) bool {
	var r Receipt
	if err := s.ReadObject("calibration-receipts", digest, &r); err != nil || r.Version != "probe-calibration/1" || !r.Passed ||
		r.Probe != id || r.Bundle != p.Bundle || r.Isolation != p.Isolation || len(r.Pins.Reference) != 3 {
		return false
	}
	a, err := jcs.SHA256Key(r.Pins)
	b, err2 := jcs.SHA256Key(p.Pins)
	if err != nil || err2 != nil || a != b {
		return false
	}
	reports := map[string]Report{}
	for _, c := range r.Controls {
		var source Report
		if s.ReadObject("probe-reports", c.Report, &source) != nil || source.Version != "probe-report/1" ||
			source.Binding != c.Binding || source.Isolation != p.Isolation || source.Bundle != p.Bundle ||
			!CompletePlan(source) || c.Gate != source.Gate.Status {
			return false
		}
		if target, good := navigationTargets[c.Role]; good && target == "" && !implemented(id) && !navigationRoutesReached(source) {
			return false
		}
		reports[c.Role] = source
		counts, err := jcs.SHA256Key(outcomes(source, id))
		claimed, err2 := jcs.SHA256Key(c.Outcomes)
		if err != nil || err2 != nil || counts != claimed {
			return false
		}
	}
	if len(r.Controls) == 3 {
		return p.Pins.Navigation == "" && implemented(id) && receiptPass(r)
	}
	return s.navigationReceiptPass(r, reports)
}

func receiptPass(r Receipt) bool {
	if len(r.Controls) != 3 {
		return false
	}
	empty, good, broken := r.Controls[0], r.Controls[1], r.Controls[2]
	count := 1
	if r.Probe == "viewer.transfer" {
		count = 4
	}
	return empty.Role == "empty" && empty.Gate == verdict.Fail && len(empty.Outcomes) == 1 && empty.Outcomes["skipped"] == count &&
		good.Role == "viewer-control/1" && good.Gate == verdict.Pass && len(good.Outcomes) == 1 && good.Outcomes[verdict.Pass] == count &&
		broken.Role == "broken" && broken.Gate == verdict.Pass && broken.Outcomes[verdict.Fail] > 0 &&
		broken.Outcomes[verdict.Fail]+broken.Outcomes[verdict.Pass] == count
}

// Calibrate executes the same adapters under the same isolation for the
// operator-declared working, empty and targeted broken controls.
func (s *Store) Calibrate(ctx context.Context, runs string, o Options, ids Controls) (map[string]CalibrationResult, error) {
	type control struct {
		id, role string
		report   Report
		digest   string
	}
	controls := []control{{id: ids.Empty, role: "empty"}, {id: ids.Working, role: "viewer-control/1"},
		{id: ids.BrokenTransfer, role: "broken"}, {id: ids.BrokenTests, role: "broken"}}
	seen := map[string]bool{}
	for i := range controls {
		c := &controls[i]
		if seen[c.id] {
			return nil, errors.New("controls must be distinct sealed runs")
		}
		seen[c.id] = true
		r, err := LoadRun(runs, c.id)
		if err != nil {
			return nil, err
		}
		c.report, c.digest, err = s.pass(ctx, r, o, true)
		r.Close()
		if err != nil {
			return nil, err
		}
	}
	working := controls[1].report
	result := map[string]CalibrationResult{}
	for offset, id := range []string{"viewer.transfer", "viewer.tests"} {
		r := Receipt{Version: "probe-calibration/1", Probe: id, Bundle: working.Bundle, Pins: working.Pins, Isolation: working.Isolation,
			Reason: "a required control expectation did not pass"}
		matches := len(working.Pins.Reference) == 3 && slices.Contains(controls[0].report.Gate.Failures, "manifest")
		archives := map[string]bool{}
		for _, c := range []control{controls[0], controls[1], controls[2+offset]} {
			matches = matches && IsDigest(c.report.Archive) && !archives[c.report.Archive] &&
				c.report.Bundle == working.Bundle && c.report.Isolation == working.Isolation && CompletePlan(c.report)
			archives[c.report.Archive] = true
			r.Controls = append(r.Controls, ControlResult{c.role, c.report.Binding, c.digest, c.report.Gate.Status, outcomes(c.report, id)})
		}
		r.Passed = matches && receiptPass(r)
		if r.Passed {
			r.Reason = "empty, working and targeted broken controls met expectations"
		}
		digest, err := s.Put("calibration-receipts", r)
		if err != nil {
			return nil, err
		}
		path, err := receiptIndex(working, id)
		if err != nil {
			return nil, err
		}
		if err := s.Publish(path, digest); err != nil {
			return nil, err
		}
		result[id] = CalibrationResult{digest, r.Passed}
	}
	return result, nil
}

func outcomes(p Report, id string) map[string]int {
	result := map[string]int{}
	for _, row := range p.Rows {
		if row.ProbeID == id {
			result[row.Outcome]++
		}
	}
	return result
}
