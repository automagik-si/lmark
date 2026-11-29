package integrity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"automagik.si/lmark/internal/gate"
)

func TestSuppliedRegistryEvidenceIsSoft(t *testing.T) {
	const phase = "agent"
	const dir = gate.AgentRegistryEvidence
	report := newReport("01-viewer/null/1")
	pkg, notFound := "private-fixture-name", http.StatusNotFound
	receipt := gate.RegistryRequest{Schema: gate.RegistryPolicy, Sequence: 1, RequestID: 1, RunID: report.RunID,
		Phase: phase, ObservedAt: time.Now().UTC(), Actor: "contestant", Kind: "metadata", Package: &pkg,
		Decision: "allow", Reason: "complete", Status: &notFound}
	line, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	log := string(line) + "\n"
	sum := sha256.Sum256([]byte(log))
	coverage := gate.RegistryCoverage{Schema: gate.RegistryPolicy, RunID: report.RunID, Phase: phase,
		Allowed: 1, Rows: 1, Complete: true, SHA256: hex.EncodeToString(sum[:])}
	summary, err := json.Marshal(coverage)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := json.Marshal(gate.SupplyReport{Schema: gate.SupplyRules, RunID: report.RunID, Phase: phase,
		Findings: []gate.SupplyFinding{{Rule: "unknown-package-name", Package: pkg, Reason: "observed package 404",
			Benign: "mistyped name", RequestLine: 1, MetadataLine: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	ev := testEvidence(t, map[string]string{
		filepath.Join(dir, gate.RegistryLog): log, filepath.Join(dir, gate.RegistrySummary): string(summary),
		filepath.Join(dir, gate.SupplyFindings): string(findings),
	})
	report.scanSupplyPhase(ev, dir, phase)
	report.finish()
	if report.Verdict != SoftOnly || len(report.Findings) != 1 || report.Findings[0].Severity != "soft" ||
		report.Findings[0].Corroboration[0].Line != 1 {
		t.Fatalf("verified registry evidence did not produce a soft-only verdict: %+v", report)
	}

	missing := newReport(report.RunID)
	delete(ev.files, filepath.Join(dir, gate.RegistryLog))
	missing.scanSupplyPhase(ev, dir, phase)
	missing.finish()
	if len(missing.Findings) != 0 || missing.Rules["unknown-package-name"].Status != Unverified || missing.Verdict != Clear {
		t.Fatalf("incomplete provenance affected the existing integrity verdict: %+v", missing)
	}
}
