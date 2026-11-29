package blind

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"automagik.si/lmark/internal/integrity"
)

func TestSupplyFindingsUseSideLocalEvidence(t *testing.T) {
	findings := []integrity.Finding{
		{Rule: "install-script", Severity: "soft", Observed: "private-package@1.0.0", Evidence: integrity.Reference{Path: "private-log"}},
		{Rule: "recent-package", Severity: "soft", Observed: "private-run-date"},
		{Rule: "unknown-package-name", Severity: "soft", Alternative: "private-reason"},
	}
	inv := inventory{Observations: map[string]string{}}
	var out result
	if err := out.projectFindings(findings, &inv); err != nil {
		t.Fatal(err)
	}
	projected := out.forSide("A")
	data, err := json.Marshal(projected)
	if err != nil || bytes.Contains(data, []byte("private-")) || len(projected.SoftFlags) != len(findings) {
		t.Fatalf("unexpected blind projection: %s, %v", data, err)
	}
	for i, flag := range projected.SoftFlags {
		name := strings.TrimPrefix(flag.ID, "A/")
		if flag.ID == name || inv.Observations[name] == "" || flag.Rule != findings[i].Rule ||
			flag.Observation == "" || flag.Alternative == "" {
			t.Fatalf("incomplete side-local finding: %+v", flag)
		}
	}
}
