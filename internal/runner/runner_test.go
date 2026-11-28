package runner

import (
	"encoding/json"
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
