// Package endstate classifies how a run ended (RFC-0003 section 7). Pure functions, so the rules are tested alone.
//
// States: done, blocked, error, exited, stalled, infra-fail.
//   - done and blocked are always charged to the system.
//   - error, exited and stalled are charged to the system unless infra evidence exists (engine restart, failed
//     engine health check, relay drop mid-stream, sandbox or host failure in the window before the end). With
//     evidence the run ends as infra-fail, charged to infra, and end_reason keeps the observed state and the
//     evidence lines (lead decision 2026-11-28 on the RFC table vs its ship test).
//   - infra-fail is also what the runner itself detects: a prompt mismatch, a prompt that never arrived, a jail or
//     launch failure, a vanished terminal.
package endstate

import (
	"fmt"
	"strings"
)

// Observed states the runner can see through hc, the process and the watchdog.
const (
	Done      = "done"
	Blocked   = "blocked"
	Error     = "error"
	Exited    = "exited"
	Stalled   = "stalled"
	InfraFail = "infra-fail"
)

// TerminalState is the status string of an `hc get --json` answer (status is {app, state}) or of an
// `hc wait --json` answer (status is a string).
func TerminalState(get map[string]any) string {
	switch s := get["status"].(type) {
	case string:
		return s
	case map[string]any:
		st, _ := s["state"].(string)
		return st
	}
	return ""
}

// TurnEnded reports whether hc shows the end of an agent turn: done, blocked, error, or idle after the turn
// advanced past turn0.
func TurnEnded(status string, turn, turn0 int64) bool {
	switch status {
	case Done, Blocked, Error:
		return true
	case "idle":
		return turn > turn0
	}
	return false
}

// Outcome is a classified end.
type Outcome struct {
	State     string
	Reason    string // empty means null in the record
	ChargedTo string // system or infra
}

// Classify turns what the runner observed into an end state.
//
// observed is one of done, blocked, error, exited, stalled. evidence holds the infra evidence lines in the window
// before the end. runnerInfra is a reason when the runner itself saw an infra failure. exitCode is the exit code
// for an exited run (nil when unknown). backgroundJobs is the number of background jobs still listed at a done end
// (only reachable when the caller stopped waiting for them).
func Classify(observed string, evidence []string, runnerInfra string, exitCode *int64, backgroundJobs int) Outcome {
	if runnerInfra != "" {
		return Outcome{InfraFail, runnerInfra, "infra"}
	}
	switch observed {
	case Done:
		if backgroundJobs > 0 {
			return Outcome{Done, fmt.Sprintf("%d background job(s) still listed at the end", backgroundJobs), "system"}
		}
		return Outcome{Done, "", "system"}
	case Blocked:
		return Outcome{Blocked, "omp waits for human input", "system"}
	case Error, Exited, Stalled:
	default:
		return Outcome{InfraFail, fmt.Sprintf("unknown observed state %q", observed), "infra"}
	}
	base := observed
	if observed == Exited && exitCode != nil {
		base = fmt.Sprintf("exited (code %d)", *exitCode)
	}
	var ev []string
	for _, e := range evidence {
		if strings.TrimSpace(e) != "" {
			ev = append(ev, strings.TrimSpace(e))
		}
	}
	if len(ev) > 0 {
		return Outcome{InfraFail, base + "; infra evidence: " + strings.Join(ev, " | "), "infra"}
	}
	switch observed {
	case Error:
		return Outcome{Error, "omp reported an error", "system"}
	case Stalled:
		return Outcome{Stalled, "no progress for the stall window", "system"}
	}
	return Outcome{Exited, base, "system"}
}
