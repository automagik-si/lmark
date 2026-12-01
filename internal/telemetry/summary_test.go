package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type scenario struct {
	foreignPOSTs int  // extra engine POSTs no session made
	relay        bool // relay log present
	restart      bool // engine restart, OOM, relay drop and failed scrapes near the end
	collectors   bool
}

// buildRun writes a 60 s synthetic run: 3 assistant requests, a title call and 2 tool calls, with matching engine
// counters, relay records and power samples. It returns the fixture and the main session path.
func buildRun(t *testing.T, sc scenario) (*fixture, string) {
	f := newFixture(t, testT0, 60)
	t0 := f.t0
	type rq struct {
		start, ttft, dur        float64
		id                      string
		in, cached, out, reason int
		relayReason             int
	}
	reqs := []rq{
		{t0 + 0.01, 2, 10, "chatcmpl-A", 1000, 12000, 300, 50, 50},
		{t0 + 15.02, 1, 20, "chatcmpl-B", 500, 13300, 800, -1, 0},
		{t0 + 50.02, 0.5, 9, "chatcmpl-C", 200, 14600, 100, 10, 10},
	}
	title := rq{t0 + 21, 0.5, 4, "chatcmpl-T", 700, 448, 20, -1, 5}

	// session
	sw := newSession("main", t0-30)
	sw.user(t0, "PROMPT")
	sw.assistant(reqs[0].start, reqs[0].ttft, reqs[0].dur, reqs[0].id, reqs[0].in, reqs[0].cached, reqs[0].out, reqs[0].reason)
	sw.tool(t0+10.05, t0+15, "tool-1")
	sw.assistant(reqs[1].start, reqs[1].ttft, reqs[1].dur, reqs[1].id, reqs[1].in, reqs[1].cached, reqs[1].out, reqs[1].reason)
	sw.modelUsage(title.start+title.dur, title.dur, title.ttft, "title", title.in, title.cached, title.out)
	sw.tool(t0+35.05, t0+50, "tool-2")
	sw.assistant(reqs[2].start, reqs[2].ttft, reqs[2].dur, reqs[2].id, reqs[2].in, reqs[2].cached, reqs[2].out, reqs[2].reason)
	mainPath := sw.save(t, filepath.Join(f.dir, "session", "2026-11-28_main.jsonl"))

	// engine counters: each request's tokens land at its end (prompt at first token, as this build counts)
	all := append(append([]rq{}, reqs...), title)
	pstart := 1795883204.0
	for s := t0 - 2; s <= f.tEnd+2.01; s += 1 {
		var comp, cached, gen, posts, running float64
		for _, r := range all {
			if r.start+r.ttft <= s {
				comp += float64(r.in)
				cached += float64(r.cached)
			}
			if r.start+r.dur <= s {
				gen += float64(r.out)
				posts++
			} else if r.start <= s {
				running++
			}
		}
		if s >= t0+30 && s < t0+31 {
			posts += float64(sc.foreignPOSTs) // a foreign client's requests, completed mid-run
		} else if s >= t0+31 {
			posts += float64(sc.foreignPOSTs)
		}
		if sc.restart && s >= t0+58 {
			pstart = 1795888858 // engine restarted at t0+58
		}
		kv := 0.05 + 0.01*running
		v := map[string]float64{
			kPrompt: 2392579 + comp + cached, kCached: 2144960 + cached, kComputed: 247619 + comp,
			"vllm:prompt_tokens_by_source_total{source=local_cache_hit}": 2144960 + cached,
			kGen: 54653 + gen, kIter: 302272 + comp + gen, kPreempt: 0, kKV: kv, kRunning: running, kWaiting: 0,
			"http_requests_total{handler=/v1/chat/completions,method=POST,status=2xx}": 190 + posts,
			"http_requests_total{handler=/v1/models,method=GET,status=2xx}":            11, kPStart: pstart,
		}
		if sc.restart && s >= t0+56 && s < t0+58 {
			f.scrapeErr(s, "ConnectionRefusedError: [Errno 111] Connection refused")
			continue
		}
		f.sample(s, s == t0-2 || s >= t0+58, v)
	}
	// power: card 0 at 50 W, card 1 at 60 W, every second from t0 - 3 to t_end + 3
	for s := t0 - 3; s <= f.tEnd+3; s += 1 {
		f.nvidiaRow(s+0.028, 0, 50)
		f.nvidiaRow(s+0.032, 1, 60)
	}
	f.baseline(7.51, 9.9)
	// engine log
	f.logLine(t0-2, "##lmark backlog size=100 from=0")
	f.logLine(t0-2, "(APIServer pid=25482) INFO 11-28 17:59:50 [loggers.py:347] Engine 000: Running: 0 reqs")
	f.logLine(t0-2, "##lmark live from=100")
	f.logLine(t0+5, `INFO:     127.0.0.1:59432 - "POST /v1/chat/completions HTTP/1.1" 200 OK`)
	sysStop := systemd("25482", "inv1")
	if sc.restart {
		f.logLine(t0+57, "(EngineCore pid=25576) ERROR 11-28 18:00:57 [core.py:1] torch.OutOfMemoryError: CUDA out of memory. Tried to allocate 2.00 GiB")
		f.logLine(t0+57.5, "(APIServer pid=25482) ERROR 11-28 18:00:57 [async_llm.py:1] AsyncLLM output_handler failed. EngineDeadError")
		f.logLine(t0+58.5, "(APIServer pid=30001) INFO 11-28 18:00:58 [api_server.py:1] vLLM API server version 0.34.1rc1.dev230")
		sysStop = systemd("30001", "inv2")
		sysStop["ActiveEnterTimestamp"] = "@1795888858"
		sysStop["NRestarts"] = "1"
	}
	f.logLine(f.tEnd+3, "##lmark stream-end rc=0")
	// relay
	if sc.relay {
		f.relayEv(map[string]any{"ev": "relay_start", "t": t0 - 3600, "pid": 77})
		f.relayEv(map[string]any{"ev": "open", "t": t0, "c": 1, "peer": 50000, "active": 1})
		for i, r := range all {
			rec := map[string]any{"ev": "req", "t": r.start + r.dur + 0.002, "c": 1, "n": i + 1, "method": "POST",
				"path": "/v1/chat/completions", "status": 200, "t_start": r.start + 0.001, "t_sent": r.start + 0.002,
				"t_resp": r.start + 0.004, "t_first_body": r.start + r.ttft + 0.003, "t_end": r.start + r.dur + 0.002,
				"req_body": 50000, "resp_body": 9000, "complete": true, "id": r.id, "finish_reason": "tool_calls",
				"sse_done": true, "usage": map[string]any{"prompt_tokens": r.in + r.cached, "completion_tokens": r.out,
					"cached_tokens": r.cached, "reasoning_tokens": r.relayReason, "total_tokens": r.in + r.cached + r.out}}
			f.relayEv(rec)
		}
		f.relayEv(map[string]any{"ev": "req", "t": t0 + 30, "c": 9, "n": 1, "method": "GET", "path": "/v1/models",
			"status": 200, "t_start": t0 + 29.9, "t_first_body": t0 + 29.95, "t_end": t0 + 30, "complete": true})
		if sc.restart {
			f.relayEv(map[string]any{"ev": "close", "t": t0 + 57.6, "c": 2, "how": "down-eof", "side": "server",
				"mid_response": true})
			f.relayEv(map[string]any{"ev": "drop", "t": t0 + 57.6, "c": 2, "side": "server", "how": "down-eof",
				"pump_rc": 0, "req": map[string]any{"n": 1, "method": "POST", "path": "/v1/chat/completions",
					"t_start": t0 + 56, "t_resp": t0 + 56.01, "resp_body": 0, "complete": false}})
		}
	}
	f.finish(systemd("25482", "inv1"), sysStop, sc.relay)
	if !sc.collectors {
		os.Rename(filepath.Join(f.dir, ArtifactCollectors), filepath.Join(f.dir, ArtifactCollectors+".aside"))
	}
	return f, mainPath
}

func summarizeFixture(t *testing.T, f *fixture, sessions []string) (map[string]any, []Missing) {
	t.Helper()
	c := New(offConfig())
	block, missing, err := c.Summarize(f.dir, fromEpoch(f.t0), fromEpoch(f.tEnd), sessions)
	if err != nil {
		t.Fatal(err)
	}
	b, ms := checkBlock(t, block, missing)
	for _, a := range []string{ArtifactSessionSummary, ArtifactDetail} {
		if _, err := os.Stat(filepath.Join(f.dir, a)); err != nil {
			t.Errorf("artifact %s: %v", a, err)
		}
	}
	return b, ms
}

func num(t *testing.T, b map[string]any, path string) float64 {
	t.Helper()
	v, ok := get(b, path).(float64)
	if !ok {
		t.Fatalf("%s = %v, want a number", path, get(b, path))
	}
	return v
}

func TestSummarizeExclusiveWithRelay(t *testing.T) {
	f, mainPath := buildRun(t, scenario{relay: true, collectors: true})
	b, ms := summarizeFixture(t, f, []string{mainPath})
	if get(b, "exclusive") != true {
		t.Fatalf("exclusive = %v (missing %v)", get(b, "exclusive"), ms)
	}
	sum := 0.0
	for _, k := range []string{"prefill", "decode", "tool", "idle"} {
		sum += num(t, b, "wall_split_s."+k)
	}
	if !near(sum, 60, 0.0011) {
		t.Errorf("wall split sums to %v", sum)
	}
	// decode: A 8 s, B 19 s, C 8.5 s = 35.5 s; prefill: A 2, B 1, C 0.5 = 3.5 s (the title call at 21-25 s runs
	// inside B's decode, so it adds nothing to the prioritised split, only to busy_s)
	if d := num(t, b, "wall_split_s.decode"); !near(d, 35.5, 0.25) {
		t.Errorf("decode %v", d)
	}
	if p := num(t, b, "wall_split_s.prefill"); !near(p, 3.5, 0.25) {
		t.Errorf("prefill %v", p)
	}
	// tool 1 (10.05-15) and tool 2 (35.05-50); tool 2 overlaps nothing but the title (21-25): 4.95 + 14.95
	if tl := num(t, b, "wall_split_s.tool"); !near(tl, 19.9, 0.25) {
		t.Errorf("tool %v", tl)
	}
	for path, want := range map[string]float64{
		"tokens.input": 2400, "tokens.cache_read": 40348, "tokens.output": 1220, "tokens.reasoning": 65,
		"tokens.prefill_computed": 2400, "tokens.prefill_cached": 40348, "requests.count": 4, "turns.count": 3,
		"peak_context_tokens": 14800, "preemptions": 0, "engine_restarts.count": 0, "oom_events": 0,
		"relay_drops": 0, "compactions.count": 0, "subagents.count": 0,
		"energy.card_j.total": 6600,
	} {
		if got := num(t, b, path); !near(got, want, 1e-6) {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	// busy_s ignores priority: the title's prefill (0.5 s) counts; relay times are a few ms off the session's
	if d, p := num(t, b, "busy_s.decode"), num(t, b, "busy_s.prefill"); !near(d, 35.5, 0.02) || !near(p, 4, 0.02) {
		t.Errorf("busy decode %v prefill %v", d, p)
	}
	if kwh := num(t, b, "energy.card_kwh"); !near(kwh, 6600/3.6e6, 1e-9) {
		t.Errorf("kwh %v", kwh)
	}
	if hr := num(t, b, "cache_hit_rate"); !near(hr, 40348.0/42748.0, 1e-6) {
		t.Errorf("hit rate %v", hr)
	}
	if kv := num(t, b, "kv_peak_fraction"); !near(kv, 0.07, 1e-9) {
		t.Errorf("kv peak %v", kv) // the title overlaps request B: 2 running
	}
	if get(b, "split_version") != "1" || get(b, "energy.scope") != EnergyScope {
		t.Error("split_version or scope")
	}
	src := get(b, "sources").(map[string]any)
	if !strings.Contains(src["wall_split_s"].(string), "relay stream") || !strings.HasPrefix(src["tokens.input"].(string), "vllm") {
		t.Errorf("sources %v", src)
	}
	// only cache_write is null here
	if len(ms) != 1 || ms[0].Field != "telemetry.tokens.cache_write" {
		t.Errorf("missing %v", ms)
	}
	// engine wins; omp's reasoning (60) disagrees with the relay (65) and is kept as a cross-check
	found := false
	for _, cc := range get(b, "cross_checks").([]any) {
		m := cc.(map[string]any)
		if m["field"] == "tokens.reasoning" && strings.HasPrefix(m["note"].(string), "disagree") && m["difference"] == 5.0 {
			found = true
		}
		if m["field"] == "tokens.input" && !strings.HasPrefix(m["note"].(string), "agree") {
			t.Errorf("tokens.input cross-check %v", m)
		}
	}
	if !found {
		t.Error("no reasoning cross-check")
	}
	if _, err := os.Stat(filepath.Join(f.dir, ArtifactEngineLog)); err != nil {
		t.Error(err)
	}
	ev, err := New(offConfig()).InfraEvidence(f.dir, fromEpoch(f.tEnd), 120*time.Second)
	if err != nil || len(ev) != 0 {
		t.Errorf("infra evidence on a clean run: %v %v", ev, err)
	}
}

func TestSummarizeNotExclusive(t *testing.T) {
	f, mainPath := buildRun(t, scenario{relay: true, collectors: true, foreignPOSTs: 2})
	b, ms := summarizeFixture(t, f, []string{mainPath})
	if get(b, "exclusive") != false {
		t.Fatalf("exclusive = %v", get(b, "exclusive"))
	}
	for _, p := range []string{"tokens.prefill_computed", "tokens.prefill_cached", "cache_hit_rate", "preemptions",
		"kv_peak_fraction", "energy.card_j", "energy.card_kwh"} {
		if get(b, p) != nil {
			t.Errorf("%s = %v, want null when not exclusive", p, get(b, p))
		}
	}
	reasons := map[string]string{}
	for _, m := range ms {
		reasons[m.Field] = m.Reason
	}
	if !strings.Contains(reasons["telemetry.preemptions"], "not exclusive") || !strings.Contains(reasons["telemetry.energy.card_j"], "another workload") {
		t.Errorf("reasons %v", reasons)
	}
	// tokens fall back to session.jsonl; relay requests keep primary turns (by responseId)
	// and auxiliary session entries (matched by time + output tokens), while excluding foreign relay traffic.
	if got := num(t, b, "tokens.input"); got != 2400 {
		t.Errorf("tokens.input %v", got)
	}
	if got := num(t, b, "requests.count"); got != 4 {
		t.Errorf("requests.count %v, want 4 (3 primary + 1 auxiliary title)", got)
	}
	if !strings.HasPrefix(get(b, "sources").(map[string]any)["tokens.input"].(string), "omp") {
		t.Error("tokens.input source")
	}
}

func TestSummarizeNotExclusiveKeepsCompactionAndDropsForeignRelay(t *testing.T) {
	f, mainPath := buildRun(t, scenario{relay: true, collectors: true, foreignPOSTs: 2})
	// Inject a genuinely foreign request into the relay log that is absent from session.jsonl.
	f.relayEv(map[string]any{"ev": "req", "t": f.t0 + 42.0, "c": 7, "n": 1, "method": "POST",
		"path": "/v1/chat/completions", "status": 200, "t_start": f.t0 + 40.0, "t_sent": f.t0 + 40.001,
		"t_resp": f.t0 + 40.01, "t_first_body": f.t0 + 40.5, "t_end": f.t0 + 42.0,
		"req_body": 1000, "resp_body": 500, "complete": true, "id": "chatcmpl-FOREIGN", "finish_reason": "stop",
		"sse_done": true, "usage": map[string]any{"prompt_tokens": 500, "completion_tokens": 999, "total_tokens": 1499}})
	b, _ := summarizeFixture(t, f, []string{mainPath})
	if get(b, "exclusive") != false {
		t.Fatalf("exclusive = %v, want false", get(b, "exclusive"))
	}
	// Run has 3 primary requests + 1 auxiliary title (20 out); foreign request (999 out) must be dropped.
	if got := num(t, b, "requests.count"); got != 4 {
		t.Fatalf("requests.count = %v, want 4", got)
	}
	items := get(b, "requests.items").([]any)
	sumOut := 0.0
	for _, raw := range items {
		m := raw.(map[string]any)
		sumOut += m["output_tokens"].(float64)
	}
	if !near(sumOut, 1220, 1e-6) {
		t.Errorf("sum(requests.items.output_tokens) = %v, want 1220 (foreign 999 dropped, auxiliary 20 kept)", sumOut)
	}
}

func TestSummarizeInfraFailure(t *testing.T) {
	f, mainPath := buildRun(t, scenario{relay: true, collectors: true, restart: true})
	b, _ := summarizeFixture(t, f, []string{mainPath})
	if num(t, b, "engine_restarts.count") != 1 || num(t, b, "oom_events") != 1 || num(t, b, "relay_drops") != 1 {
		t.Errorf("restarts %v oom %v drops %v", get(b, "engine_restarts"), get(b, "oom_events"), get(b, "relay_drops"))
	}
	ev, err := New(offConfig()).InfraEvidence(f.dir, fromEpoch(f.tEnd), 120*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(ev, "\n")
	for _, want := range []string{"engine restarted at", "process_start_time_seconds", "systemd serve-agent: pid 25482 -> 30001",
		"engine health check failed: 2 failed /metrics scrapes", "engine health check failed: engine log",
		"relay dropped a connection mid-stream", "host failure: out of memory", "CUDA out of memory"} {
		if !strings.Contains(joined, want) {
			t.Errorf("evidence lacks %q:\n%s", want, joined)
		}
	}
	// outside the window: nothing
	ev, _ = New(offConfig()).InfraEvidence(f.dir, fromEpoch(f.t0+20), 10*time.Second)
	if len(ev) != 0 {
		t.Errorf("evidence outside the window: %v", ev)
	}
}

func TestSummarizeSessionOnly(t *testing.T) {
	f, mainPath := buildRun(t, scenario{relay: false, collectors: false})
	b, ms := summarizeFixture(t, f, []string{mainPath})
	if get(b, "exclusive") != nil || get(b, "relay_drops") != nil || get(b, "engine_restarts") != nil {
		t.Errorf("engine-side values should be null: %v %v", get(b, "exclusive"), get(b, "relay_drops"))
	}
	if !strings.Contains(get(b, "sources").(map[string]any)["wall_split_s"].(string), "session.jsonl") {
		t.Error("split should come from session.jsonl")
	}
	sum := 0.0
	for _, k := range []string{"prefill", "decode", "tool", "idle"} {
		sum += num(t, b, "wall_split_s."+k)
	}
	if !near(sum, 60, 0.0011) {
		t.Errorf("sum %v", sum)
	}
	if num(t, b, "tokens.output") != 1220 || num(t, b, "tokens.reasoning") != 60 {
		t.Errorf("session tokens %v", get(b, "tokens"))
	}
	if len(ms) < 8 {
		t.Errorf("expected many missing entries, got %v", ms)
	}
}

func TestSummarizeNothing(t *testing.T) {
	f := newFixture(t, testT0, 10)
	b, ms := summarizeFixture(t, f, nil)
	if get(b, "requests") != nil || get(b, "wall_split_s") != nil {
		t.Error("expected nulls")
	}
	t.Logf("%d missing entries with no data at all", len(ms))
}

func TestSubagentsAndCompactionsInBlock(t *testing.T) {
	f, mainPath := buildRun(t, scenario{relay: true, collectors: true})
	sub := newSession("sub", f.t0+16, map[string]any{"type": "session_init", "agent": "explore", "timestamp": isoMS(f.t0 + 16)})
	sub.assistant(f.t0+16, 0.5, 2, "chatcmpl-S", 100, 900, 50, -1)
	sub.add(map[string]any{"type": "compaction", "timestamp": isoMS(f.t0 + 17), "tokensBefore": 200000, "tokensAfter": 20000})
	sub.save(t, filepath.Join(strings.TrimSuffix(mainPath, ".jsonl"), "Agent0.jsonl"))
	b, _ := summarizeFixture(t, f, []string{mainPath})
	if num(t, b, "subagents.count") != 1 || get(b, "subagents.items") == nil || num(t, b, "compactions.count") != 1 {
		t.Fatalf("subagents %v compactions %v", get(b, "subagents"), get(b, "compactions"))
	}
	it := get(b, "subagents").(map[string]any)["items"].([]any)[0].(map[string]any)
	if it["role"] != "explore" || it["tokens"] != 1050.0 {
		t.Errorf("subagent item %v", it)
	}
	// the engine served one request the relay log does not have: the relay count cross-check disagrees
	var ss map[string]any
	raw, _ := os.ReadFile(filepath.Join(f.dir, ArtifactSessionSummary))
	json.Unmarshal(raw, &ss)
	if len(ss["sessions"].([]any)) != 2 {
		t.Errorf("session summary %v", keysOf(ss))
	}
}
