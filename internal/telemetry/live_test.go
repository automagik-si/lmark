package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestLiveIdleWindow runs the real collectors against the inference container around an idle window: Baseline,
// Start, an idle window around a session that makes no model request, Stop, Summarize, InfraEvidence. It sends no
// model request (scraping /metrics and nvidia-smi are not GPU workloads). Opt-in:
//
//	LMARK_TELEMETRY_LIVE=1 [LMARK_TELEMETRY_LIVE_DIR=<run dir>] [LMARK_TELEMETRY_LIVE_WINDOW_S=120] \
//	  go test -run TestLiveIdleWindow -v -timeout 15m ./internal/telemetry
func TestLiveIdleWindow(t *testing.T) {
	if os.Getenv("LMARK_TELEMETRY_LIVE") == "" {
		t.Skip("set LMARK_TELEMETRY_LIVE=1 to run against the live engine")
	}
	runDir := os.Getenv("LMARK_TELEMETRY_LIVE_DIR")
	if runDir == "" {
		runDir = t.TempDir()
	}
	window := 120.0
	if v, err := strconv.ParseFloat(os.Getenv("LMARK_TELEMETRY_LIVE_WINDOW_S"), 64); err == nil {
		window = v
	}
	c := New(DefaultConfig())
	tb := time.Now()
	if err := c.Baseline(runDir); err != nil {
		t.Fatal(err)
	}
	t.Logf("baseline took %.1f s", time.Since(tb).Seconds())
	run, err := c.Start(runDir, "live/idle/1")
	if err != nil {
		t.Fatal(err)
	}
	p0 := run.Progress()
	time.Sleep(3 * time.Second)
	t0 := time.Now()
	sw := newSession("live-idle", epoch(t0)-1)
	sw.user(epoch(t0), "idle window: no model request")
	sess := sw.save(t, filepath.Join(runDir, "session", "live-idle.jsonl"))
	time.Sleep(time.Duration(window * float64(time.Second)))
	tEnd := time.Now()
	p1 := run.Progress()
	time.Sleep(2500 * time.Millisecond) // one engine sample after t_end + 1 s
	ts := time.Now()
	if err := run.Stop(); err != nil {
		t.Fatal(err)
	}
	stopS := time.Since(ts).Seconds()
	block, missing, err := c.Summarize(runDir, t0, tEnd, []string{sess})
	if err != nil {
		t.Fatal(err)
	}
	b, ms := checkBlock(t, block, missing)
	ev, err := c.InfraEvidence(runDir, tEnd, 120*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{"t0": t0.UTC(), "t_end": tEnd.UTC(), "stop_s": stopS, "progress_start": p0,
		"progress_end": p1, "telemetry": json.RawMessage(block), "missing": json.RawMessage(missing),
		"infra_evidence": ev}
	if err := writeJSON(filepath.Join(runDir, "live-result.json"), out); err != nil {
		t.Fatal(err)
	}
	t.Logf("progress start: %s", fmtProgress(p0))
	t.Logf("progress end:   %s", fmtProgress(p1))
	t.Logf("exclusive=%v restarts=%v oom=%v drops=%v preemptions=%v kv=%v kwh=%v; %d missing; evidence %v; stop %.1f s",
		get(b, "exclusive"), get(b, "engine_restarts.count"), get(b, "oom_events"), get(b, "relay_drops"),
		get(b, "preemptions"), get(b, "kv_peak_fraction"), get(b, "energy.card_kwh"), len(ms), ev, stopS)
	t.Logf("result: %s", filepath.Join(runDir, "live-result.json"))
}
