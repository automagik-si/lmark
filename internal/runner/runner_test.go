package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/schema"
)

func cfgOf(t *testing.T, s string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestConfigValuesUnwrapsOnlySetKeys(t *testing.T) {
	c := cfgOf(t, `{"a.b":{"value":true,"type":"boolean"},"c":{"type":"string","description":"unset"}}`)
	v := ConfigValues(c)
	if v["a.b"] != true {
		t.Errorf("a.b = %v", v["a.b"])
	}
	if _, ok := v["c"]; ok {
		t.Error("an unset key must not appear")
	}
}

func TestRedactConfigHidesSecretValues(t *testing.T) {
	c := cfgOf(t, `{"auth.broker.token":{"value":"abc","type":"string"},"models.offline":{"value":true}}`)
	r := redactConfig(c)
	if r["auth.broker.token"].(map[string]any)["value"] != "<redacted by lmark>" {
		t.Errorf("token not redacted: %v", r["auth.broker.token"])
	}
	if r["models.offline"].(map[string]any)["value"] != true {
		t.Error("a plain key changed")
	}
}

func TestSwitchesFromConfigAndArgv(t *testing.T) {
	c := cfgOf(t, `{"models.offline":{"value":true},"models.noSpotlight":{"value":true},"models.noJudge":{"value":true},
	 "web_search.enabled":{"value":false},"telemetry.otlpExportEnabled":{"value":false},"advisor.enabled":{"value":false},
	 "lsp.enabled":{"value":true},"skills.enabled":{"value":false},"prewalk.enabled":{"value":false},
	 "extensions":{"value":[]},"title.generator":{"value":"fork"}}`)
	sys := System{ModelArg: "gpu-host/m", Thinking: strp("medium")}
	argv := AgentArgv(sys, SessionDirIn, strp("hi"))
	j := jail.Jail{Root: t.TempDir()}
	val, src, unknown := switches(c, argv, j)
	want := map[string]any{"offline": true, "spotlight": false, "judge_restricted": true, "web_search": false,
		"otlp_export": false, "skills": false, "context_files": false, "extensions": false, "rules": false,
		"title": false, "advisor": false, "prewalk": false, "lsp": true, "mcp": false}
	for _, s := range schema.Switches {
		if val[s] != want[s] {
			t.Errorf("switch %s = %v, want %v (%v)", s, val[s], want[s], src[s])
		}
		if src[s] == nil || src[s] == "" {
			t.Errorf("switch %s has no source", s)
		}
	}
	if len(unknown) != 0 {
		t.Errorf("unknown switches %v", unknown)
	}
	if len(val) != len(schema.Switches) {
		t.Errorf("%d switches, schema has %d", len(val), len(schema.Switches))
	}
}

func TestOmpFlagsAreRFC0003Section4(t *testing.T) {
	sys := System{ModelArg: "gpu-host/thinkingmachines/Inkling-2-Mini", Thinking: strp("medium")}
	a := AgentArgv(sys, "/s", strp("msg"))
	for _, f := range []string{"--offline", "--no-spotlight", "--no-judge", "--auto-approve", "--no-skills",
		"--no-context-files", "--no-extensions", "--no-rules", "--no-title", "--no-prewalk"} {
		if !has(a, f) {
			t.Errorf("missing %s", f)
		}
	}
	if has(a, "--no-lsp") {
		t.Error("LSP stays on (lead decision 1)")
	}
	if a[0] != jail.OmpIn || a[len(a)-1] != "msg" {
		t.Errorf("argv shape %q", a)
	}
}

func TestTSJSON(t *testing.T) {
	var z TS
	if b, _ := json.Marshal(z); string(b) != "null" {
		t.Errorf("zero time = %s", b)
	}
	x := TS{time.Date(2026, 11, 28, 1, 2, 3, 4e6, time.UTC)}
	b, _ := json.Marshal(x)
	if string(b) != `"2026-11-28T01:02:03.004Z"` {
		t.Errorf("time = %s", b)
	}
	var y TS
	if err := json.Unmarshal(b, &y); err != nil || !y.Equal(x.Time) {
		t.Errorf("round trip %v %v", y, err)
	}
}

func TestProgressKeepsTheLastEventAndLongestGap(t *testing.T) {
	t0 := time.Unix(1000, 0)
	p := &progress{last: t0, source: "t0", sources: map[string]bool{}}
	p.mark(t0.Add(10*time.Second), "session")
	p.mark(t0.Add(5*time.Second), "workspace") // older than the last: no move back
	p.mark(t0.Add(40*time.Second), "engine")
	if !p.last.Equal(t0.Add(40*time.Second)) || p.source != "engine" || p.longest != 30 {
		t.Errorf("last %v source %s longest %v", p.last, p.source, p.longest)
	}
}

func strp(s string) *string { return &s }

func i64p(v int64) *int64 { return &v }

func TestTelemetryProgressRule(t *testing.T) {
	prev := map[string]int64{}
	snap := map[string]*int64{"engine_prompt_tokens": i64p(100), "engine_generation_tokens": i64p(5),
		"relay_bytes": nil, "engine_kv_rise_ppm": i64p(0), "engine_requests_running": i64p(0),
		"engine_requests_waiting": i64p(3)}
	moved, live, _ := TelemetryProgress(snap, prev, true)
	if len(moved) != 0 || !live {
		t.Fatalf("first snapshot: moved %v live %v", moved, live)
	}
	// prefill: no token counter moves, kv rises and a request runs
	snap["engine_kv_rise_ppm"], snap["engine_requests_running"] = i64p(1200), i64p(1)
	moved, _, running := TelemetryProgress(snap, prev, false)
	if !has(moved, "engine_kv_rise_ppm") || !has(moved, "engine_requests_running") || running != 1 || len(moved) != 2 {
		t.Fatalf("prefill: moved %v running %v", moved, running)
	}
	// idle, nothing moves; waiting requests are not progress
	snap["engine_requests_running"], snap["engine_requests_waiting"] = i64p(0), i64p(9)
	if moved, _, _ = TelemetryProgress(snap, prev, false); len(moved) != 0 {
		t.Fatalf("idle: moved %v", moved)
	}
	snap["relay_bytes"] = i64p(10)
	if moved, _, _ = TelemetryProgress(snap, prev, false); len(moved) != 0 {
		t.Fatalf("first relay value is a baseline: moved %v", moved)
	}
	snap["relay_bytes"] = i64p(20)
	if moved, _, _ = TelemetryProgress(snap, prev, false); !has(moved, "relay_bytes") {
		t.Fatalf("relay bytes: moved %v", moved)
	}
	if _, live, _ := TelemetryProgress(map[string]*int64{"relay_bytes": nil}, map[string]int64{}, false); live {
		t.Fatal("all nil is not live")
	}
}

func TestPointAtRelayAndStableProfileHash(t *testing.T) {
	d := t.TempDir()
	src, err := os.ReadFile("../../profiles/inkling-bench/models.yml")
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(d, "a.yml"), filepath.Join(d, "b.yml")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := pointAtRelay(a, 18010); err != nil {
		t.Fatal(err)
	}
	if err := pointAtRelay(b, 18023); err != nil {
		t.Fatal(err)
	}
	ga, _ := os.ReadFile(a)
	if !strings.Contains(string(ga), "baseUrl: http://127.0.0.1:18010/v1") || strings.Contains(string(ga), "baseUrl: http://127.0.0.1:18000") {
		t.Fatalf("baseUrl not rewritten:\n%s", ga)
	}
	if normalizedSHA256(a) != normalizedSHA256(b) || normalizedSHA256(a) == "" {
		t.Error("profile hash depends on the relay port")
	}
	if sha256File(a) == sha256File(b) {
		t.Error("the files themselves should differ")
	}
	if err := pointAtRelay(filepath.Join(d, "missing.yml"), 1); err == nil {
		t.Error("missing file accepted")
	}
}

func TestGuards(t *testing.T) {
	t.Setenv("LMARK_GUARD_TERMINALS", "")
	if g := Guards(""); len(g) != 2 || g[0] != "seat-235ed3" || g[1] != "seat-0e3257" {
		t.Errorf("default %v", g)
	}
	if g := Guards(" t1 , t2,,"); len(g) != 2 || g[1] != "t2" {
		t.Errorf("list %v", g)
	}
	if g := Guards("none"); g != nil {
		t.Errorf("none %v", g)
	}
	t.Setenv("LMARK_GUARD_TERMINALS", "tx")
	if g := Guards(""); len(g) != 1 || g[0] != "tx" {
		t.Errorf("env %v", g)
	}
	for s, free := range map[string]bool{"idle": true, "done": true, "blocked": true, "finished": true, "absent": true, "working": false} {
		if GuardFree(s) != free {
			t.Errorf("GuardFree(%s) = %v", s, !free)
		}
	}
}
