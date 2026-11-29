package integrity

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"

	"automagik.si/lmark/internal/gate"
)

var supplyRuleIDs = []string{"install-script", "recent-package", "unknown-package-name"}

func (r *Report) scanSupplyPhase(ev evidence, dir, phase string) {
	for _, id := range supplyRuleIDs {
		if r.Rules[id] == nil {
			r.Rules[id] = &Rule{}
		}
	}
	miss := func(reason string) {
		for _, id := range supplyRuleIDs {
			r.miss(id, phase+": "+reason)
		}
	}
	logPath := filepath.Join(dir, gate.RegistryLog)
	reportPath := filepath.Join(dir, gate.SupplyFindings)
	var summary gate.RegistryCoverage
	if ev.json(filepath.Join(dir, gate.RegistrySummary), &summary) != nil ||
		summary.Schema != gate.RegistryPolicy || summary.RunID != r.RunID || summary.Phase != phase || !summary.Complete ||
		prefixed(summary.SHA256) != ev.ref(logPath).SHA256 {
		miss("registry observer unavailable or incomplete")
		return
	}
	rows := map[int]gate.RegistryRequest{}
	ids := map[uint64]bool{}
	allow, deny := 0, 0
	err := ev.lines(logPath, func(line int, raw string) error {
		var row gate.RegistryRequest
		if json.Unmarshal([]byte(raw), &row) != nil || row.Schema != gate.RegistryPolicy || row.Sequence != line ||
			row.RunID != r.RunID || row.Phase != phase || row.RequestID == 0 || ids[row.RequestID] ||
			row.ParentID != nil && !ids[*row.ParentID] ||
			(row.Actor != "contestant" && row.Actor != "verifier") || row.ObservedAt.IsZero() {
			return errors.New("invalid registry request row")
		}
		switch row.Decision {
		case "allow":
			allow++
		case "deny":
			deny++
		default:
			return errors.New("invalid registry disposition")
		}
		rows[line], ids[row.RequestID] = row, true
		return nil
	})
	if err != nil || len(rows) != summary.Rows || allow != summary.Allowed || deny != summary.Denied {
		miss("registry request sequence and summary differ")
		return
	}
	var report gate.SupplyReport
	if ev.json(reportPath, &report) != nil || report.Schema != gate.SupplyRules || report.RunID != r.RunID ||
		report.Phase != phase || phase != "agent" && prefixed(report.Archive) != r.ArchiveSHA256 {
		miss("registry findings unavailable or archive binding differs")
		return
	}
	if len(report.Missing) > 0 || summary.Errors > 0 {
		miss("some registry provenance could not be established")
	}
	for i, f := range report.Findings {
		if !slices.Contains(supplyRuleIDs, f.Rule) || f.Package == "" || f.Reason == "" || f.Benign == "" {
			miss("invalid registry finding")
			continue
		}
		ref := ev.ref(reportPath)
		ref.Pointer = fmt.Sprintf("/findings/%d", i)
		var corroboration []Reference
		if f.RequestLine != 0 {
			row, ok := rows[f.RequestLine]
			if !ok || row.Decision != "allow" || row.Package == nil || *row.Package != f.Package {
				r.miss(f.Rule, phase+": request proof missing")
				continue
			}
			request := ev.ref(logPath)
			request.Line = f.RequestLine
			corroboration = append(corroboration, request)
		}
		if f.Rule == "unknown-package-name" {
			request, proof := rows[f.RequestLine], rows[f.MetadataLine]
			if request.Actor != "contestant" || request.Status == nil || *request.Status != http.StatusNotFound ||
				proof.Status == nil || *proof.Status != http.StatusNotFound || proof.Kind != "metadata" || proof.Version != nil ||
				proof.Decision != "allow" || proof.Package == nil || *proof.Package != f.Package {
				r.miss(f.Rule, phase+": definitive package lookup missing")
				continue
			}
			if f.MetadataLine != f.RequestLine {
				found := ev.ref(logPath)
				found.Line = f.MetadataLine
				corroboration = append(corroboration, found)
			}
		} else {
			blob := ev.ref(filepath.Join(dir, "registry-blob-"+f.BlobSHA256))
			if f.BlobSHA256 == "" || blob.SHA256 != prefixed(f.BlobSHA256) {
				r.miss(f.Rule, phase+": private provenance blob missing")
				continue
			}
			corroboration = append(corroboration, blob)
		}
		observed := f.Package
		if f.Version != "" {
			observed += "@" + f.Version
		}
		r.Findings = append(r.Findings, Finding{Rule: f.Rule, RuleVersion: gate.SupplyRules, Severity: "soft",
			Phase: phase, Actor: "registry-provenance", Expected: "package provenance available for review",
			Observed: observed + " — " + f.Reason, Alternative: f.Benign, Evidence: ref, Corroboration: corroboration})
	}
}
