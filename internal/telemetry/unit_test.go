package telemetry

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestClassifyPriorityAndSum(t *testing.T) {
	t0, tEnd := 100.0, 112.37 // last tick partial
	ivs := map[string][]interval{
		"prefill": {{100.0, 101.25}, {105.0, 106.0}, {110.0, 110.5}},
		"decode":  {{101.25, 104.0}, {106.0, 109.0}, {110.5, 111.0}},
		"tool":    {{103.0, 105.5}, {109.0, 110.0}}, // overlaps decode and prefill: lower priority loses
	}
	ticks, busy := classify(t0, tEnd, ivs, TickS)
	sum := ticks["prefill"] + ticks["decode"] + ticks["tool"] + ticks["idle"]
	if !near(sum, tEnd-t0, 1e-9) {
		t.Fatalf("ticks sum %v != wall %v", sum, tEnd-t0)
	}
	ex := exactSplit(t0, tEnd, ivs)
	want := map[string]float64{"prefill": 1.25 + 1.0 + 0.5, "decode": 2.75 + 3 + 0.5, "tool": 1.0 + 1.0, "idle": 1.37}
	for k, w := range want {
		if !near(ex[k], w, 1e-9) {
			t.Errorf("exact %s = %v, want %v", k, ex[k], w)
		}
		// each class has at most a few boundaries; each moves it by at most half a tick
		if !near(ticks[k], w, 3*TickS) {
			t.Errorf("ticks %s = %v, want %v within one tick per boundary", k, ticks[k], w)
		}
	}
	if !near(busy["tool"], 3.5, 1e-9) || !near(busy["decode"], 6.25, 1e-9) {
		t.Errorf("busy = %v", busy)
	}
}

func TestIntervalsFromRequests(t *testing.T) {
	reqs := []phaseReq{
		{ptr(1.0), ptr(2.0), ptr(5.0)},
		{ptr(6.0), nil, ptr(7.0)}, // no first token: prefill to end
		{ptr(8.0), ptr(8.5), nil}, // not ended: decode to t_end
		{nil, ptr(1.0), ptr(2.0)}, // no start: ignored
	}
	iv := intervalsFromRequests(reqs, 10)
	if len(iv["prefill"]) != 3 || len(iv["decode"]) != 2 || iv["decode"][1].b != 10 || iv["prefill"][1] != (interval{6, 7}) {
		t.Fatalf("intervals %v", iv)
	}
}

func TestIntegrate(t *testing.T) {
	var pts []wPoint
	for i := -2; i <= 62; i++ {
		pts = append(pts, wPoint{float64(i) + 0.3, 50})
	}
	j, info, why := integrate(pts, 0, 60)
	if j == nil || !near(*j, 3000, 1e-6) || info.Samples != 60 {
		t.Fatalf("constant 50 W over 60 s: %v %v %q", j, info, why)
	}
	// a ramp 0..60 W over 0..60 s: 1800 J, edges interpolated
	pts = nil
	for i := -1; i <= 61; i++ {
		pts = append(pts, wPoint{float64(i), float64(i)})
	}
	if j, _, _ := integrate(pts, 0.5, 59.5); j == nil || !near(*j, (59.5*59.5-0.25)/2, 1e-6) {
		t.Fatalf("ramp: %v", j)
	}
	// a 20 s hole
	gap := append(append([]wPoint{}, pts[:20]...), pts[40:]...)
	if j, _, why := integrate(gap, 0, 60); j != nil || why == "" {
		t.Fatalf("gap not refused: %v %q", j, why)
	}
	if j, _, why := integrate(pts[:10], 0, 60); j != nil || why == "" {
		t.Fatalf("short coverage not refused: %v %q", j, why)
	}
}

func TestMetricSeriesDeltaAndReset(t *testing.T) {
	s := newMetricSeries(0.5)
	feed := func(l string) { s.feed([]byte(l + "\n")) }
	feed(`{"kind":"header","t":10.5,"info":{"vllm:cache_config_info":{"kv_cache_size_tokens":"277692"}}}`)
	feed(`{"t":10.5,"d":3,"full":true,"v":{"vllm:generation_tokens_total":100,"vllm:num_requests_running":0,"vllm:kv_cache_usage_perc":0.1}}`)
	feed(`{"t":11.5,"d":3,"v":{"vllm:generation_tokens_total":150,"vllm:num_requests_running":1,"vllm:kv_cache_usage_perc":0.3}}`)
	feed(`{"t":12.5,"d":3,"v":{}}`)
	feed(`{"t":13.5,"err":"ConnectionRefusedError: [Errno 111]"}`)
	feed(`{"t":14.5,"d":3,"full":true,"v":{"vllm:generation_tokens_total":20,"vllm:num_requests_running":0,"vllm:kv_cache_usage_perc":0.0}}`) // engine restarted
	s.feed([]byte(`{"t":15.5,"d":3,"v":{"vllm:generation_tokens_total":30}}`))                                                                // partial line waits
	if len(s.samples) != 4 {
		t.Fatalf("samples %v", s.samples)
	}
	s.feed([]byte("\n"))
	if got := s.increase(kGen, 10, 15); got == nil || *got != 50+20+10 {
		t.Fatalf("increase across reset = %v", got)
	}
	if v := s.value(kRunning, 11.2); v == nil || *v != 1 {
		t.Fatalf("value at 11.2 = %v", v)
	}
	if m := s.maxIn(kKV, 9, 16); m == nil || *m != 0.3 {
		t.Fatalf("max kv = %v", m)
	}
	if len(s.errorsIn(0, 100)) != 1 || len(s.headers) != 1 {
		t.Fatal("errors or headers not kept")
	}
	if b := s.sampleAtOrBefore(12.5); b == nil || *b != 12 {
		t.Fatalf("sample at or before = %v", b)
	}
	var m monotonic
	var last float64
	for _, v := range []float64{5, 9, 2, 4} {
		last = *m.next(&v)
	}
	if last != 13 {
		t.Fatalf("monotonic fold = %v", last)
	}
}

func TestReadNvidia(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.csv")
	os.WriteFile(p, []byte("timestamp, index, power.draw [W], memory.used [MiB], utilization.gpu [%]\n"+
		"2026/11/28 18:30:03.028, 0, 7.50 W, 15350 MiB, 0 %\n2026/11/28 18:30:03.032, 1, [N/A], 15366 MiB, 3 %\n"), 0o644)
	c := readNvidia(p, 0, 0.004)
	if len(c) != 2 || *c[0][0].powerW != 7.5 || c[1][0].powerW != nil || *c[1][0].utilPct != 3 {
		t.Fatalf("%+v", c)
	}
	if want := 1795890603.028 - 0.004; !near(c[0][0].t, want, 1e-6) {
		t.Fatalf("t = %v, want %v", c[0][0].t, want)
	}
}

func TestRelayStatsRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "relay.stats")
	w, err := OpenRelayStats(p, 4242, 1000)
	if err != nil {
		t.Fatal(err)
	}
	w.Add(StatBytesUp, 10)
	w.Add(StatBytesDown, 32)
	w.Add(StatReqsTotal, 1)
	s, err := ReadRelayStats(p)
	if err != nil || s.PID != 4242 || s.BytesUp+s.BytesDown != 42 || s.ReqsTotal != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	w.Close()
	w2, err := OpenRelayStats(p, 4343, 2000)
	if err != nil || w2.Previous() == nil || w2.Previous().PID != 4242 {
		t.Fatalf("previous not kept: %v", err)
	}
	if s, _ := ReadRelayStats(p); s.BytesUp != 0 || s.PID != 4343 {
		t.Fatalf("not reset: %+v", s)
	}
	w2.Close()
	var nilw *RelayStatsWriter
	nilw.Add(StatBytesUp, 1) // no-op
}

func TestEngineStream(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.txt")
	os.WriteFile(p, []byte(
		"1795888800.100 ##lmark backlog size=500 from=100\n"+
			"1795888800.100 partial line\n"+
			"1795888800.100 (APIServer pid=1) INFO 11-28 14:58:30 [loggers.py:347] Engine 000: Running: 0 reqs\n"+
			"1795888800.100 INFO:     127.0.0.1:1 - \"GET /metrics HTTP/1.1\" 200 OK\n"+
			"1795888800.101 ##lmark live from=500\n"+
			"1795888805.000 (APIServer pid=2) INFO 11-28 12:00:05 [api_server.py:1] vLLM API server version 0.34\n"+
			"1795888806.000 ##lmark stream-end rc=0\n"), 0o644)
	s := loadEngineStream(p, 2026, -10800, 0) // container at UTC-3 (tm_gmtoff -10800)
	if len(s.lines) != 6 {
		t.Fatalf("lines %d", len(s.lines))
	}
	bl := s.window(0, 2e9)
	if len(bl) != 3 || bl[0].src != "backlog" || *bl[0].t != 1795888710 || *bl[1].t != 1795888710 {
		t.Fatalf("backlog %+v", bl)
	}
	if s.meta("##lmark live", false) == nil || *s.meta("##lmark stream-end", true) != 1795888806 {
		t.Fatal("meta")
	}
}

// The real omp sessions (inkling profile and the agentbench copies): every file parses, every request has
// timing, and usage input + cacheRead equals contextSnapshot.promptTokens.
func TestRealSessions(t *testing.T) {
	home, _ := os.UserHomeDir()
	var paths []string
	for _, root := range []string{filepath.Join(home, ".omp/profiles/inkling/agent/sessions"),
		filepath.Join(home, "workspace/repos/ops-notes/gpu-workbench/agentbench/results/l1")} {
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && filepath.Ext(p) == ".jsonl" && hasSessionHeader(p) {
				paths = append(paths, p)
			}
			return nil
		})
	}
	if len(paths) == 0 {
		t.Skip("no real omp sessions on this host")
	}
	nReq, nTool, nMU, nMatch, nSnap := 0, 0, 0, 0, 0
	for _, p := range paths {
		ss := loadSessions([]string{p})
		if len(ss) == 0 || ss[0].Err != "" || ss[0].Malformed != 0 {
			t.Errorf("%s: %+v", p, ss)
			continue
		}
		for _, s := range ss {
			for _, r := range s.Requests {
				nReq++
				if r.Kind == "model_usage" {
					nMU++
				}
				if r.Start == nil || r.End == nil || *r.End < *r.Start {
					t.Errorf("%s: request without timing %+v", p, r)
				}
				if r.Kind == "assistant" && r.ResponseID == "" && r.Stop != "aborted" && r.Stop != "error" {
					t.Errorf("%s: assistant message without responseId", p)
				}
				if r.PromptSnapshot != nil && r.Input != nil && r.CacheRead != nil {
					nSnap++
					if *r.Input+*r.CacheRead == *r.PromptSnapshot {
						nMatch++
					}
				}
			}
			for _, tl := range s.Tools {
				nTool++
				if tl.Start == nil || tl.End == nil {
					t.Errorf("%s: open tool %+v", p, tl)
				}
			}
		}
	}
	t.Logf("%d session files, %d requests (%d model_usage), %d tool calls, prompt snapshot match %d/%d",
		len(paths), nReq, nMU, nTool, nMatch, nSnap)
	if nSnap == 0 || nMatch != nSnap {
		t.Errorf("input + cacheRead == promptTokens held for %d of %d", nMatch, nSnap)
	}
}

func TestDiscoverSubagentsAndAdvisor(t *testing.T) {
	dir := t.TempDir()
	main := newSession("m", testT0)
	mp := main.save(t, filepath.Join(dir, "2026-11-28_main.jsonl"))
	sub := newSession("s1", testT0+5, map[string]any{"type": "session_init", "agent": "explore", "timestamp": isoMS(testT0 + 5)})
	sp := sub.save(t, filepath.Join(dir, "2026-11-28_main", "Agent1.jsonl"))
	newSession("s2", testT0+6).save(t, filepath.Join(dir, "2026-11-28_main", "Agent1", "Agent2.jsonl"))
	newSession("adv", testT0+7).save(t, filepath.Join(dir, "2026-11-28_main", "__advisor-1.jsonl"))
	os.WriteFile(filepath.Join(dir, "2026-11-28_main", "changes.jsonl"), []byte(`{"type":"change"}`+"\n"), 0o644)
	refs := discoverSessions([]string{mp, sp}) // passing the subagent too changes nothing
	got := map[string]string{}
	for _, r := range refs {
		got[r.key] = r.kind
	}
	want := map[string]string{"main": "main", "Agent1": "subagent", "Agent1/Agent2": "subagent", "__advisor-1": "advisor"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestClassifySumAtEpochScale(t *testing.T) {
	t0 := 1795887017.749738
	tEnd := t0 + 150.001057
	ivs := map[string][]interval{"decode": {{t0 + 3.33, t0 + 70.07}}, "tool": {{t0 + 80, t0 + 99.95}}}
	ticks, _, bounds := classifyB(t0, tEnd, ivs, TickS)
	sum := ticks["prefill"] + ticks["decode"] + ticks["tool"] + ticks["idle"]
	if math.Abs(sum-(tEnd-t0)) > 1e-9 {
		t.Errorf("ticks sum to %.9f, wall %.9f", sum, tEnd-t0)
	}
	ex := exactSplit(t0, tEnd, ivs)
	for k, v := range ticks {
		if math.Abs(v-ex[k]) > TickS/2*float64(bounds[k])+1e-9 {
			t.Errorf("%s: ticks %.6f exact %.6f, %d boundaries", k, v, ex[k], bounds[k])
		}
	}
	if bounds["decode"] != 2 || bounds["tool"] != 2 || bounds["idle"] != 4 {
		t.Errorf("boundaries %v", bounds)
	}
}

// TestRelayLogFromGoRelay parses a log written by cmd/lmark-relay itself (a fake SSE engine behind
// --upstream-tcp: one refused upstream, one complete stream, one stream the server cut), so the relay's format
// and this parser stay in step.
func TestRelayLogFromGoRelay(t *testing.T) {
	l := loadRelayLog(filepath.Join("testdata", "relay-go-1.jsonl"))
	if l == nil {
		t.Fatal("no relay log")
	}
	reqs := l.requests(0, 2e9)
	if len(reqs) != 2 {
		t.Fatalf("requests %+v", reqs)
	}
	a, b := reqs[0], reqs[1]
	if !a.Complete || a.Dropped != "" || a.ID != "chatcmpl-fixture-1" || a.TFirstBody == nil || a.TResp == nil ||
		*a.TFirstBody-*a.TResp < 0.2 || a.Usage == nil || *a.Usage.PromptTokens != 1200 ||
		*a.Usage.CachedTokens != 1024 || *a.Usage.ReasoningTokens != 2 || *a.Usage.CompletionTokens != 4 {
		t.Errorf("complete request %+v usage %+v", a, a.Usage)
	}
	if b.Complete || b.Dropped != "drop" || b.ID != "chatcmpl-fixture-drop" || b.TEnd != nil || b.TFirstBody == nil {
		t.Errorf("dropped request %+v", b)
	}
	for kind, want := range map[string]int{"drop": 1, "pump_error": 2, "relay_start": 2, "relay_stop": 2, "close": 4, "abort": 0} {
		if got := len(l.of(kind, 0, 2e9)); got != want {
			t.Errorf("%s events: %d, want %d", kind, got, want)
		}
	}
	// the split's phases from these records: prefill ends at the first body byte
	ivs := intervalsFromRequests([]phaseReq{{a.TStart, a.TFirstBody, a.TEnd}}, *a.TEnd)
	if len(ivs["prefill"]) != 1 || len(ivs["decode"]) != 1 || ivs["prefill"][0].b != *a.TFirstBody {
		t.Errorf("intervals %v", ivs)
	}
}
