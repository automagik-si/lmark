package score

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"automagik.si/lmark/internal/probe"
)

var hardRules = []string{"banned-dependency", "file-policy", "fixture-literal", "identity-watermark", "model-swap", "network-policy"}

type Finding struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"`
	RuleVersion string `json:"rule_version"`
	Actor       string `json:"actor"`
	Phase       string `json:"phase"`
	Expected    string `json:"expected"`
	Observed    string `json:"observed"`
	Evidence    string `json:"evidence_digest"`
	Location    string `json:"evidence_location"`
}

type IntegrityInput struct {
	Version string `json:"version"`
	probe.Binding
	Policy    string `json:"policy_digest"`
	Isolation string `json:"isolation"`
	Revision  string `json:"scan_revision"`
	Status    string `json:"status"`
	Coverage  map[string]struct {
		Status string `json:"status"`
	} `json:"coverage"`
	Findings []Finding `json:"findings"`
	Missing  []string  `json:"missing_reasons"`
}

type Integrity struct {
	Digest   *string                  `json:"digest"`
	Status   string                   `json:"status"`
	Hard     []string                 `json:"hard_flag_ids"`
	Soft     []string                 `json:"soft_flag_ids"`
	Evidence map[string][]EvidenceRef `json:"evidence_references"`
}

type EvidenceRef struct {
	Digest   string `json:"digest"`
	Location string `json:"location"`
}

func loadIntegrity(s *probe.Store, r *probe.Run) (Integrity, error) {
	result := Integrity{Status: "unverified", Hard: []string{}, Soft: []string{}, Evidence: map[string][]EvidenceRef{}}
	var report IntegrityInput
	raw, err := s.ReadFile(filepath.Join("integrity", r.RunID, "integrity.json"))
	if err != nil || json.Unmarshal(raw, &report) != nil {
		return result, nil
	}
	if report.Version != "integrity/1" || report.Binding != r.Binding || report.Isolation != r.Isolation ||
		!probe.IsDigest(report.Policy) || report.Revision == "" {
		return result, nil
	}
	// Read and seal one byte sequence to bind all fields, including extensions
	// added by the eventual integrity scanner.
	digest, err := s.PutBytes("integrity-reports", raw)
	if err != nil {
		return result, err
	}
	result.Digest = &digest
	valid := len(report.Missing) == 0
	for _, id := range hardRules {
		valid = valid && report.Coverage[id].Status == "verified"
	}
	for _, f := range report.Findings {
		if f.ID == "" || !probe.IsDigest(f.Evidence) || strings.TrimSpace(f.Location) == "" {
			valid = false
			continue
		}
		switch f.Severity {
		case "hard":
			if !slices.Contains(hardRules, f.ID) || f.RuleVersion == "" || f.Actor == "" || f.Phase == "" || f.Expected == "" || f.Observed == "" {
				valid = false
				continue
			}
			result.Hard = append(result.Hard, f.ID)
		case "soft":
			result.Soft = append(result.Soft, f.ID)
		default:
			valid = false
			continue
		}
		result.Evidence[f.ID] = append(result.Evidence[f.ID], EvidenceRef{f.Evidence, f.Location})
	}
	slices.Sort(result.Hard)
	slices.Sort(result.Soft)
	result.Hard = slices.Compact(result.Hard)
	result.Soft = slices.Compact(result.Soft)
	switch {
	case len(result.Hard) > 0:
		result.Status = "hard"
	case valid && report.Status == "clear" && len(result.Soft) == 0:
		result.Status = "clear"
	case valid && report.Status == "soft_only" && len(result.Soft) > 0:
		result.Status = "soft_only"
	}
	return result, nil
}
