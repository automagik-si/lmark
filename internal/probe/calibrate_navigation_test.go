package probe

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"automagik.si/lmark/internal/verdict"
)

func TestReadNavigationControlsGateFailureMap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	store := Store{Root: root}
	index := filepath.Join(dir, "controls.json")

	// Use all the required controls and the checked-in negative declarations so
	// that the corrected index must pass the full reader, including archive binding.
	rows := make([]map[string]any, 0, len(navigationTargets))
	var altD map[string]any
	for name, target := range navigationTargets {
		archive := Digest([]byte(name))
		if target != "" {
			raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "probe-calibration", "expectations", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var expectation controlExpectation
			if err := json.Unmarshal(raw, &expectation); err != nil {
				t.Fatal(err)
			}
			archive = expectation.Archive
			folder := filepath.Join(dir, name)
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, "expected-probes.json"), raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		row := map[string]any{
			"name": name, "target_probe": target, "archive_sha256": strings.TrimPrefix(archive, "sha256:"),
			"expected_gate_failures": map[string]string{},
		}
		if name == "viewer-alt-d" {
			altD = row
		}
		rows = append(rows, row)
	}
	manifest := map[string]any{"axe_core_sha256": strings.TrimPrefix(axeDigest, "sha256:"), "controls": rows}
	writeIndex := func() {
		t.Helper()
		raw, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(index, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	altD["expected_gate_failures"] = []string{}
	writeIndex()
	var typeError *json.UnmarshalTypeError
	if _, err := store.readNavigationControls(index); !errors.As(err, &typeError) ||
		typeError.Field != "controls.expected_gate_failures" || !strings.HasPrefix(err.Error(), "parse control index:") {
		t.Fatalf("expected an index parse error for the failure map, got %v", err)
	}
	altD["expected_gate_failures"] = map[string]string{}
	writeIndex()
	controls, err := store.readNavigationControls(index)
	if err != nil {
		t.Fatal(err)
	}
	for _, control := range controls {
		if control.Name == "viewer-alt-d" {
			if control.Target != "" || control.Failures == nil || len(control.Failures) != 0 {
				t.Fatalf("expected a positive control with an empty failure map, got %+v", control)
			}
			return
		}
	}
	t.Fatal("corrected index did not load viewer-alt-d")
}

func TestControlFailuresAreBoundToFixtureAndSurface(t *testing.T) {
	const id = "viewer.keyboard"
	expectation := controlExpectation{
		Target: "viewer.data",
		Collateral: map[string][]controlCaseScope{
			id: {{Set: "hidden", Surface: "arena"}},
		},
	}
	report := Report{Plan: []Case{
		{ProbeID: id, Set: "hidden", Surface: "arena"},
		{ProbeID: id, Set: "hidden", Surface: "compare"},
		{ProbeID: id, Set: "public", Surface: "arena"},
	}, Rows: []Row{{Outcome: verdict.Fail}, {Outcome: verdict.Pass}, {Outcome: verdict.Pass}}}
	if !controlCasesMatch(report, id, false, expectation) {
		t.Fatal("declared hidden arena failure rejected")
	}
	for _, i := range []int{1, 2} {
		report.Rows[i].Outcome = verdict.Fail
		if controlCasesMatch(report, id, false, expectation) {
			t.Fatal("unrelated failure accepted")
		}
		report.Rows[i].Outcome = verdict.Pass
	}
	report.Rows[0].Outcome = verdict.Unverified
	if controlCasesMatch(report, id, false, expectation) {
		t.Fatal("loss of evidence accepted as an expected failure")
	}
}
