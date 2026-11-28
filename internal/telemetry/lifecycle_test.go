package telemetry

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeNvidiaSMI answers the GPU list query and runs a -lms loop like nvidia-smi does (a test fixture).
const fakeNvidiaSMI = `#!/bin/sh
case "$*" in
*noheader*) echo "0, NVIDIA GeForce RTX 4060 Ti, 620.70.06, 165.00 W, 16380 MiB"
            echo "1, NVIDIA GeForce RTX 4060 Ti, 620.70.06, 165.00 W, 16380 MiB"; exit 0 ;;
esac
echo "timestamp, index, power.draw [W], memory.used [MiB], utilization.gpu [%]"
while :; do
  ts=$(date -u +%Y/%m/%d\ %H:%M:%S.%3N)
  echo "$ts, 0, 7.50 W, 15350 MiB, 0 %"
  echo "$ts, 1, 10.02 W, 15366 MiB, 0 %"
  sleep 0.2
done
`

func TestLifecycleLocal(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not on this host (the container-side scripts run with it)")
	}
	dir := t.TempDir()
	var scrapes atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		n := scrapes.Add(1)
		lbl := `{engine="0",model_name="thinkingmachines/Inkling-2-Mini"}`
		fmt.Fprintf(w, "# HELP vllm:generation_tokens_total x\nvllm:generation_tokens_total%s %d.0\n", lbl, 54653+10*n)
		fmt.Fprintf(w, "vllm:generation_tokens_created%s 1.79e9\n", lbl)
		fmt.Fprintf(w, "vllm:prompt_tokens_total%s 2392579.0\nvllm:prompt_tokens_cached_total%s 2144960.0\n", lbl, lbl)
		fmt.Fprintf(w, "vllm:num_requests_running%s 1.0\nvllm:num_requests_waiting%s 0.0\n", lbl, lbl)
		fmt.Fprintf(w, "vllm:kv_cache_usage_perc%s 0.125\nvllm:num_preemptions_total%s 0.0\n", lbl, lbl)
		fmt.Fprintf(w, "vllm:cache_config_info{engine=\"0\",kv_cache_size_tokens=\"277692\"} 1.0\n")
		fmt.Fprintf(w, "vllm:iteration_tokens_total_bucket{engine=\"0\",le=\"1.0\"} 5.0\n")
		fmt.Fprintf(w, "http_requests_total{handler=\"/v1/chat/completions\",method=\"POST\",status=\"2xx\"} 190.0\n")
		fmt.Fprintf(w, "process_start_time_seconds 1.79588320376e+09\npython_gc_objects_collected_total{generation=\"0\"} 1.0\n")
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	smi := filepath.Join(dir, "nvidia-smi")
	os.WriteFile(smi, []byte(fakeNvidiaSMI), 0o755)
	engineLog := filepath.Join(dir, "serve-agent.log")
	os.WriteFile(engineLog, []byte("(APIServer pid=1) INFO 11-28 16:26:51 [startup.py:96] non-default args: {}\n"), 0o644)
	relayLog, relayStats := filepath.Join(dir, "relay.jsonl"), filepath.Join(dir, "relay.stats")
	os.WriteFile(relayLog, []byte(`{"ev":"relay_start","t":1.0,"pid":1}`+"\n"), 0o644)
	sw, err := OpenRelayStats(relayStats, 4242, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer sw.Close()

	cfg := offConfig()
	cfg.EnginePort, _ = strconv.Atoi(port)
	cfg.EngineLog, cfg.NvidiaSMI, cfg.EngineUnit = engineLog, smi, "lmark-test-no-such-unit"
	cfg.ScrapeEvery, cfg.GPUEveryMS, cfg.BaselineDuration = 200*time.Millisecond, 200, time.Second
	cfg.RelayLog, cfg.RelayStats = relayLog, relayStats
	c := New(cfg)
	runDir := filepath.Join(dir, "run")

	if err := c.Baseline(runDir); err != nil {
		t.Fatal(err)
	}
	var bl baselineFile
	if err := readJSON(filepath.Join(runDir, ArtifactBaseline), &bl); err != nil || len(bl.Cards) != 2 ||
		bl.Cards[0].MeanW == nil || *bl.Cards[0].MeanW != 7.5 || bl.Cards[0].Samples < 3 || len(bl.GPUs) != 2 {
		t.Fatalf("baseline %+v %v", bl, err)
	}
	if bl.Idle { // the fake engine generates tokens between the two probe scrapes
		t.Error("baseline idle despite engine activity")
	}

	// through Bind, as cmd/lmark wires it against the runner's own copy of the interfaces
	run, err := Bind[foreignRun](c).Start(runDir, "00-smoke/test/1")
	if err != nil {
		t.Fatal(err)
	}
	p0 := run.Progress()
	if p0["engine_generation_tokens"] == nil {
		t.Fatalf("no engine progress right after Start: %v", p0)
	}
	sw.Add(StatBytesUp, 1000)
	sw.Add(StatBytesDown, 5000)
	f, _ := os.OpenFile(engineLog, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprintln(f, `INFO:     127.0.0.1:59432 - "POST /v1/chat/completions HTTP/1.1" 200 OK`)
	f.Close()
	rf, _ := os.OpenFile(relayLog, os.O_APPEND|os.O_WRONLY, 0)
	now := epoch(time.Now())
	fmt.Fprintf(rf, `{"ev":"open","t":%.4f,"c":5,"peer":1,"active":1}`+"\n", now)
	rf.Close()

	time.Sleep(1200 * time.Millisecond)
	t0 := time.Now()
	time.Sleep(1500 * time.Millisecond)
	tEnd := time.Now()
	p1 := run.Progress()
	time.Sleep(1300 * time.Millisecond)
	if *p1["engine_generation_tokens"] <= *p0["engine_generation_tokens"] || p1["relay_bytes"] == nil ||
		*p1["relay_bytes"] != 6000 || *p1["engine_requests_running"] != 1 || *p1["engine_kv_usage_ppm"] != 125000 {
		t.Errorf("progress p0 %s p1 %s", fmtProgress(p0), fmtProgress(p1))
	}
	if err := run.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := run.Stop(); err != nil { // idempotent
		t.Fatal(err)
	}

	var meta collectorsMeta
	if err := readJSON(filepath.Join(runDir, ArtifactCollectors), &meta); err != nil || meta.Stopped == nil {
		t.Fatalf("collectors.json %v", err)
	}
	if len(meta.Stopped.Killed) != 0 {
		t.Errorf("collectors had to be killed: %v", meta.Stopped.Killed)
	}
	for name, code := range meta.Stopped.ExitCodes {
		if code == nil {
			t.Errorf("%s did not exit", name)
		}
	}
	if meta.Started.Snapshot.Clock == nil || meta.Started.Snapshot.Clock.RTTS > 0.5 {
		t.Errorf("clock %+v", meta.Started.Snapshot.Clock)
	}
	relay, _ := os.ReadFile(filepath.Join(runDir, ArtifactRelayLog))
	if strings.Contains(string(relay), "relay_start") || !strings.Contains(string(relay), `"ev":"open"`) {
		t.Errorf("relay log copy should hold only what came after Start: %q", relay)
	}
	stream, _ := os.ReadFile(filepath.Join(runDir, ArtifactEngineStream))
	for _, want := range []string{"##lmark backlog", "non-default args", "##lmark live", "POST /v1/chat/completions", "##lmark stream-end"} {
		if !strings.Contains(string(stream), want) {
			t.Errorf("engine stream lacks %q:\n%s", want, stream)
		}
	}
	csv, _ := os.ReadFile(filepath.Join(runDir, ArtifactNvidia))
	if n := strings.Count(string(csv), "\n"); n < 10 {
		t.Errorf("nvidia-smi.csv has %d lines", n)
	}

	block, missing, err := c.Summarize(runDir, t0, tEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, ms := checkBlock(t, block, missing)
	if get(b, "engine_restarts.count") != 0.0 || get(b, "oom_events") != 0.0 || get(b, "relay_drops") != 0.0 {
		t.Errorf("events %v %v %v", get(b, "engine_restarts"), get(b, "oom_events"), get(b, "relay_drops"))
	}
	if get(b, "energy.card_j") != nil { // no session file: exclusivity cannot be established
		t.Errorf("energy without exclusivity: %v", get(b, "energy"))
	}
	t.Logf("missing: %d entries; scrapes served: %d", len(ms), scrapes.Load())
	ev, err := c.InfraEvidence(runDir, tEnd, 120*time.Second)
	if err != nil || len(ev) != 0 {
		t.Errorf("evidence %v %v", ev, err)
	}
}

// foreignRun and foreignTelemetry stand for the runner package's copies of the interfaces: distinct named types
// with the same methods.
type foreignRun interface {
	Progress() map[string]*int64
	Stop() error
}

type foreignTelemetry interface {
	Baseline(runDir string) error
	Start(runDir, runID string) (foreignRun, error)
	InfraEvidence(runDir string, tEnd time.Time, window time.Duration) ([]string, error)
	Summarize(runDir string, t0, tEnd time.Time, sessionPaths []string) (block json.RawMessage, missing json.RawMessage, err error)
}

var _ foreignTelemetry = Bind[foreignRun](nil)

func fmtProgress(p map[string]*int64) string {
	var parts []string
	for _, k := range []string{"engine_prompt_tokens", "engine_generation_tokens", "engine_requests_running",
		"engine_kv_usage_ppm", "engine_kv_rise_ppm", "relay_bytes", "relay_requests"} {
		if v := p[k]; v != nil {
			parts = append(parts, fmt.Sprintf("%s=%d", k, *v))
		} else {
			parts = append(parts, k+"=nil")
		}
	}
	return strings.Join(parts, " ")
}
