package runner

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/serving"
)

// Each run has its own lmark-relay (lead, 2026-11-28): the shared relay on 127.0.0.1:18000 is never used for lmark
// runs. The run relay listens on a spare port of the build host, pumps to the engine port in the container like the
// shared one, logs to the run directory, and stops after the run.
const (
	RelayLogPath   = "artifacts/logs/relay.jsonl"
	RelayStatsPath = "artifacts/telemetry/relay.stats"
	RelayOutPath   = "artifacts/logs/relay.out"
	EnginePort     = 8000
	relayPortFirst = 18010
	relayPortLast  = 18049
)

// RunRelay is the run's own relay process.
type RunRelay struct {
	RecordCapture bool   `json:"record_capture,omitempty"`
	AuditModels   bool   `json:"audit_models,omitempty"`
	PID           int    `json:"pid"`
	Port          int    `json:"port"`
	Bin           string `json:"bin"`
	BinSHA256     string `json:"bin_sha256"`
	Log           string `json:"log"`
	Stats         string `json:"stats"`
	StartedAt     TS     `json:"started_at"`
	StoppedAt     TS     `json:"stopped_at"`
	StopHow       string `json:"stop_how,omitempty"`
	StopSent      TS     `json:"stop_sent_at"`
}

// URL is the relay's base URL (without /v1).
func (rr *RunRelay) URL() string { return "http://127.0.0.1:" + strconv.Itoa(rr.Port) }

// RelayBin is lmark-relay next to the lmark binary (LMARK_RELAY_BIN overrides).
func RelayBin() string {
	if b := os.Getenv("LMARK_RELAY_BIN"); b != "" {
		return b
	}
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Join(filepath.Dir(exe), "lmark-relay")
}

func portFree(p int) bool {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// spare picks LMARK_RELAY_PORT, or the first free port of 18010-18049.
func sparePort() (int, error) {
	if v := os.Getenv("LMARK_RELAY_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || !portFree(p) {
			return 0, fmt.Errorf("LMARK_RELAY_PORT=%s is not a free port", v)
		}
		return p, nil
	}
	for p := relayPortFirst; p <= relayPortLast; p++ {
		if portFree(p) {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free relay port in %d-%d", relayPortFirst, relayPortLast)
}

// StartRelay starts the run's relay as a detached process (it outlives `lmark prepare` until `lmark run` stops
// it) and waits until it accepts connections.
func StartRelay(dir string, port int, nullAgent bool) (*RunRelay, error) {
	return startRelay(dir, port, nullAgent, false, "")
}

func startRelay(dir string, port int, nullAgent, auditModels bool, recordRun string) (*RunRelay, error) {
	bin := RelayBin()
	if _, err := os.Stat(bin); err != nil {
		return nil, fmt.Errorf("lmark-relay not found at %s (build ./cmd/lmark-relay)", bin)
	}
	if port == 0 {
		p, err := sparePort()
		if err != nil {
			return nil, err
		}
		port = p
	} else if !portFree(port) {
		return nil, fmt.Errorf("relay port %d is taken", port)
	}
	rr := &RunRelay{RecordCapture: recordRun != "", AuditModels: auditModels, Port: port, Bin: bin, BinSHA256: sha256File(bin), Log: filepath.Join(dir, RelayLogPath),
		Stats: filepath.Join(dir, RelayStatsPath)}
	for _, p := range []string{rr.Log, rr.Stats, filepath.Join(dir, RelayOutPath)} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
	}
	out, err := os.OpenFile(filepath.Join(dir, RelayOutPath), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	args := []string{strconv.Itoa(port), strconv.Itoa(EnginePort), "--log", rr.Log, "--stats", rr.Stats,
		"--incus-target", serving.IncusTarget, "--incus-project", serving.IncusProject}
	if auditModels {
		args = append(args, "--audit-models")
	}
	if recordRun != "" {
		args = append(args, "--record-root", dir, "--record-run", recordRun)
	}
	if nullAgent {
		args = append(args, "--null-agent")
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	rr.StartedAt = TS{time.Now()}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	rr.PID = cmd.Process.Pid
	go func() { _ = cmd.Wait() }() // reaps it when this process is still its parent
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
			c.Close()
			return rr, nil
		}
		if !rr.Alive() {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	rr.Stop()
	return nil, fmt.Errorf("lmark-relay did not listen on %d (see %s)", port, RelayOutPath)
}

// Alive reports whether the relay process still runs (not a zombie, still lmark-relay on its port).
func (rr *RunRelay) Alive() bool {
	if rr == nil || rr.PID <= 0 {
		return false
	}
	st, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", rr.PID))
	if err != nil {
		return false
	}
	s := string(st)
	if i := strings.LastIndexByte(s, ')'); i < 0 || len(s) < i+3 || s[i+2] == 'Z' {
		return false
	}
	cl, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", rr.PID))
	return strings.Contains(string(cl), "lmark-relay") && strings.Contains(string(cl), "\x00"+strconv.Itoa(rr.Port)+"\x00")
}

// Stop ends the relay with SIGTERM (it logs relay_stopping, closes connections and logs relay_stop), and SIGKILL
// after 10 s.
func (rr *RunRelay) Stop() {
	if rr == nil {
		return
	}
	if !rr.Alive() {
		if rr.StopHow == "" {
			rr.StopHow = "already exited"
		}
		if rr.StoppedAt.IsZero() {
			rr.StoppedAt = TS{time.Now()}
		}
		return
	}
	sent := TS{time.Now()}
	if err := syscall.Kill(rr.PID, syscall.SIGTERM); err != nil {
		rr.StopHow = "SIGTERM failed: " + err.Error()
		rr.StoppedAt = TS{time.Now()}
		return
	}
	rr.StopSent = sent
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && rr.Alive() {
		time.Sleep(100 * time.Millisecond)
	}
	rr.StopHow = "SIGTERM"
	if rr.Alive() {
		_ = syscall.Kill(rr.PID, syscall.SIGKILL)
		rr.StopHow = "SIGKILL after 10 s"
	}
	rr.StoppedAt = TS{time.Now()}
}

// RelayStartLine is the relay_start event of the run relay's log (version and target), if any.
func (rr *RunRelay) RelayStartLine() map[string]any {
	f, err := os.Open(rr.Log)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var e map[string]any
		if json.Unmarshal(sc.Bytes(), &e) == nil && e["ev"] == "relay_start" {
			return e
		}
	}
	return nil
}

// Route describes the run relay for serving.relay.route.
func (rr *RunRelay) Route() string {
	return fmt.Sprintf("127.0.0.1:%d on the build host (the run's own lmark-relay, sha256 %s) > one `incus exec` "+
		"pump per connection > container 127.0.0.1:%d", rr.Port, short(rr.BinSHA256), EnginePort)
}

// UseRelay points the runner's own GETs (/v1/models, /metrics, the sandbox check probe) at the run relay.
func UseRelay(rr *RunRelay) {
	if rr != nil {
		serving.Relay = rr.URL()
	}
}
