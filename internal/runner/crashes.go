package runner

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/hc"
	"automagik.si/lmark/internal/telemetry"
)

const (
	sandboxStatusPath = "artifacts/runner/bwrap-status.jsonl"
	agentExitPath     = "artifacts/runner/agent-exit.json"
	relayExitPath     = "artifacts/runner/relay-exit.json"
	priorRelayPath    = "artifacts/runner/relay-exit-before-replacement.json"
	engineHealthPath  = "artifacts/telemetry/engine-health-failure.json"
)

func saveEngineBoundary(dir, stage string, null bool) (telemetry.Boundary, error) {
	path := telemetry.ArtifactPrepareBoundary
	if stage == "end" {
		path = telemetry.ArtifactEndBoundary
	}
	b := telemetry.Boundary{Error: "null agent: no serving engine"}
	if !null {
		b = telemetry.ReadBoundary(telemetry.DefaultConfig())
	} else {
		b.StartedAt = time.Now().UTC()
		b.CapturedAt = b.StartedAt
	}
	if err := writeJSON(filepath.Join(dir, path), b); err != nil {
		return b, err
	}
	return b, writeJSON(filepath.Join(dir, "artifacts/serving/unit-at-"+stage+".json"), b.Unit)
}

type agentExitEvidence struct {
	Before        hc.Answer `json:"terminal_before_stop"`
	After         hc.Answer `json:"terminal_after_stop"`
	StopRequested TS        `json:"stop_requested_at"`
	ChildLive     bool      `json:"bwrap_child_alive_at_stop"`
	Forced        bool      `json:"forced_fallback"`
}

type sandboxStatus struct {
	PID  int  `json:"child-pid"`
	Code *int `json:"exit-code"`
}

func readSandboxStatus(path string) (sandboxStatus, error) {
	var status sandboxStatus
	f, err := os.Open(path)
	if err != nil {
		return status, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var line sandboxStatus
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return status, err
		}
		if line.PID > 0 {
			status.PID = line.PID
		}
		if line.Code != nil {
			status.Code = line.Code
		}
	}
	return status, sc.Err()
}

func childRunning(path string) bool {
	status, err := readSandboxStatus(path)
	if err != nil || status.PID <= 0 || status.Code != nil {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", status.PID))
	if err != nil {
		return false
	}
	end := strings.LastIndex(string(b), ") ")
	return end >= 0 && len(b) > end+2 && b[end+2] != 'Z' && b[end+2] != 'X'
}

type crashSource struct {
	Name   string   `json:"source"`
	Count  *int64   `json:"count"`
	Reason string   `json:"reason"`
	Files  []string `json:"files"`
}

type crashEvidence struct {
	Observed int64         `json:"observed"`
	Sources  []crashSource `json:"sources"`
}

func count(n int64) *int64 { return &n }

func teardownExit(code int) bool {
	switch code {
	case 0, 128 + int(syscall.SIGHUP), 128 + int(syscall.SIGTERM), 128 + int(syscall.SIGKILL):
		return true
	}
	return false
}

func terminalExit(a hc.Answer) (int64, bool) {
	if n, ok := a.Int("signal"); ok && n > 0 && n < 128 {
		return 128 + n, true
	}
	switch a.Str("signal") {
	case "SIGHUP":
		return 128 + int64(syscall.SIGHUP), true
	case "SIGTERM":
		return 128 + int64(syscall.SIGTERM), true
	case "SIGKILL":
		return 128 + int64(syscall.SIGKILL), true
	}
	return a.Int("exit_code")
}

func agentCrashes(dir string, null bool) (crashSource, crashSource) {
	jail := crashSource{Name: "jail", Files: []string{sandboxStatusPath, agentExitPath}, Reason: "bwrap exit status is unavailable"}
	agent := crashSource{Name: "omp", Files: jail.Files, Reason: "omp exit or teardown is unavailable"}
	if null {
		agent.Reason = "null agent: omp was not launched"
	}
	var exit agentExitEvidence
	if readJSON(filepath.Join(dir, agentExitPath), &exit) != nil {
		return jail, agent
	}
	child, statusErr := readSandboxStatus(filepath.Join(dir, sandboxStatusPath))
	exitCode, haveCode := terminalExit(exit.After)
	finished := exit.After.Str("state") == "finished"
	planned := exit.Before.Live() && exit.ChildLive && !exit.StopRequested.IsZero() && !exit.Forced
	// Herdr records the outer bwrap status. A matching inner status attributes
	// the exit to omp. For a group teardown bwrap can die before reporting it.
	if statusErr == nil && child.PID > 0 && child.Code != nil {
		if finished && haveCode && int64(*child.Code) == exitCode {
			jail.Count, jail.Reason = count(0), "bwrap reported and propagated its child exit status"
		} else if finished && haveCode && !planned {
			jail.Count, jail.Reason = count(1), "bwrap exited with a different status from its child"
		}
		if !null {
			switch {
			case planned && teardownExit(*child.Code):
				agent.Count, agent.Reason = count(0), "omp exited during recorded runner teardown"
			default:
				agent.Count, agent.Reason = count(1), "omp exited unexpectedly"
			}
		}
	}
	if statusErr == nil && finished && planned && haveCode && teardownExit(int(exitCode)) &&
		(child.Code == nil || teardownExit(*child.Code)) {
		jail.Count, jail.Reason = count(0), "bwrap stopped during recorded runner teardown"
		if !null && child.Code == nil {
			agent.Count, agent.Reason = count(0), "omp was alive immediately before recorded jail teardown"
		}
	} else if finished && !planned && statusErr == nil && child.Code == nil && haveCode && exitCode != 0 {
		jail.Count, jail.Reason = count(1), "bwrap exited nonzero without a child exit status"
	}
	return jail, agent
}

func relayCrashes(dir, path string) crashSource {
	s := crashSource{Name: "relay", Files: []string{path, RelayLogPath}, Reason: "relay process evidence is unavailable"}
	var rr RunRelay
	if readJSON(filepath.Join(dir, path), &rr) != nil || rr.PID <= 0 || rr.StartedAt.IsZero() {
		return s
	}
	switch rr.StopHow {
	case "already exited", "SIGKILL after 10 s":
		s.Count, s.Reason = count(1), "relay exited before runner teardown or required a forced kill"
		return s
	}
	s.Reason = "relay lifecycle log lacks its orderly stop after the runner sent SIGTERM"
	if rr.StopHow != "SIGTERM" || rr.StopSent.IsZero() {
		return s
	}
	f, err := os.Open(filepath.Join(dir, RelayLogPath))
	if err != nil {
		return s
	}
	defer f.Close()
	var started, stopping, stopped, prematureStop bool
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e struct {
			Event string  `json:"ev"`
			PID   int     `json:"pid"`
			T     float64 `json:"t"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		t := time.UnixMilli(int64(e.T*1000 + 0.5))
		switch e.Event {
		case "relay_start":
			started = e.PID == rr.PID && !t.Before(rr.StartedAt.Truncate(time.Millisecond))
			stopping, stopped, prematureStop = false, false, false
		case "relay_stopping":
			if started {
				prematureStop = t.Before(rr.StopSent.Time)
				stopping = !prematureStop
			}
		case "relay_stop":
			stopped = stopping && !t.After(rr.StoppedAt.Time.Add(time.Millisecond))
		}
	}
	if prematureStop {
		s.Count, s.Reason = count(1), "relay started shutting down before the runner sent SIGTERM"
	} else if sc.Err() == nil && started && stopped {
		s.Count, s.Reason = count(0), "relay logged an orderly stop after the runner sent SIGTERM"
	}
	return s
}

func collectCrashes(dir string, null bool) (*int64, string, error) {
	engine := crashSource{Name: "engine", Files: []string{telemetry.ArtifactPrepareBoundary, telemetry.ArtifactEndBoundary},
		Reason: "serving unit identity, restart count, health or fatal-log coverage is incomplete"}
	if null {
		engine.Reason = "null agent: no serving engine"
	} else {
		var prepare, end telemetry.Boundary
		if readJSON(filepath.Join(dir, telemetry.ArtifactPrepareBoundary), &prepare) == nil &&
			readJSON(filepath.Join(dir, telemetry.ArtifactEndBoundary), &end) == nil {
			engine.Count = prepare.Crashes(end)
			if engine.Count != nil {
				engine.Reason = "serving unit invocation, restart count, state and fatal-log counters compared"
			}
		}
		var healthFailed bool
		if readJSON(filepath.Join(dir, engineHealthPath), &healthFailed) == nil && healthFailed {
			engine.Files = append(engine.Files, engineHealthPath)
			if engine.Count == nil || *engine.Count == 0 {
				engine.Count, engine.Reason = count(1), "the run collector observed failed engine health"
			}
		}
	}
	jail, agent := agentCrashes(dir, null)
	relay := relayCrashes(dir, relayExitPath)
	evidence := crashEvidence{Sources: []crashSource{engine, relay, jail, agent}}
	if _, err := os.Stat(filepath.Join(dir, priorRelayPath)); err == nil {
		prior := relayCrashes(dir, priorRelayPath)
		prior.Name = "prior relay"
		evidence.Sources = append(evidence.Sources, prior)
	}
	var missing []string
	for _, s := range evidence.Sources {
		if s.Count == nil {
			missing = append(missing, s.Name+": "+s.Reason)
		} else {
			evidence.Observed += *s.Count
		}
	}
	if err := writeJSON(filepath.Join(dir, telemetry.ArtifactCrashEvidence), evidence); err != nil {
		return nil, "", err
	}
	if len(missing) != 0 {
		return nil, strings.Join(missing, "; "), nil
	}
	return &evidence.Observed, "", nil
}
