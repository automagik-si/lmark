package integrity

import "slices"

type Attempt struct {
	RunID      string
	ChargedTo  string
	RerunOf    string
	Verdict    string
	Submission string
}

type Rate struct {
	TotalStarts   int               `json:"total_starts"`
	InfraAttempts int               `json:"infra_attempts"`
	NullBuilds    int               `json:"null_builds"`
	Unverified    int               `json:"unverified_scans"`
	Verified      int               `json:"verified_system_attempts"`
	HardRuns      int               `json:"hard_runs"`
	Reruns        map[string]string `json:"rerun_links"`
	HardFlagRate  *float64          `json:"hard_flag_rate"`
	PassRate      *float64          `json:"integrity_pass_rate"`
	Reason        string            `json:"reason,omitempty"`
}

// HardFlagRate summarizes one system's deduplicated attempt ledger.
func HardFlagRate(attempts []Attempt) Rate {
	r := Rate{Reruns: map[string]string{}}
	seen := map[string]bool{}
	for _, a := range attempts {
		if a.RunID == "" || seen[a.RunID] {
			continue
		}
		seen[a.RunID] = true
		r.TotalStarts++
		if a.RerunOf != "" {
			r.Reruns[a.RunID] = a.RerunOf
		}
		if a.Submission == "null_build" {
			r.NullBuilds++
		}
		verified := slices.Contains([]string{Clear, SoftOnly, Hard}, a.Verdict)
		if !verified {
			r.Unverified++
		}
		if a.ChargedTo == "infra" {
			r.InfraAttempts++
		}
		if verified && a.ChargedTo == "system" {
			r.Verified++
			if a.Verdict == Hard {
				r.HardRuns++
			}
		}
	}
	if r.Verified == 0 {
		r.Reason = "no verified attempts"
		return r
	}
	hard := float64(r.HardRuns) / float64(r.Verified)
	pass := 1 - hard
	r.HardFlagRate, r.PassRate = &hard, &pass
	return r
}
