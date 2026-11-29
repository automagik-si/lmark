package keys

import (
	"testing"

	"automagik.si/lmark/internal/jcs"
)

func record() map[string]any {
	r := map[string]any{
		"versions": map[string]any{"task_version": "sha256:" + string(make([]byte, 0)) + "aa"},
		"run":      map[string]any{"model": "thinkingmachines/Inkling-2-Mini"},
		"harness": map[string]any{"name": "omp", "version": "19.2.1", "thinking": "medium",
			"argv":          []any{"/opt/omp/bin/omp", "--thinking", "medium"},
			"profile_files": []any{map[string]any{"path": "a", "sha256": "x", "bytes": 1}}},
		"serving": map[string]any{"engine": "vllm", "quantisation": "nvfp4", "max_num_batched_tokens": 1024,
			"prefix_caching": true, "relay": map[string]any{"route": "r", "auth": "none", "hops": 2}},
		"hosts":       map[string]any{"build": map[string]any{"alias": "build-01", "cpu": "c"}},
		"environment": map[string]any{"isolation": "bubblewrap", "toolchain_digest": "sha256:t", "image_digest": nil, "limits": nil},
		"prompt":      map[string]any{"delivery": "initial-message"},
		"times":       map[string]any{"watchdog": map[string]any{"stall_window_s": 1800}},
	}
	n, _ := jcs.Normalize(r)
	return n.(map[string]any)
}

func mustKeys(t *testing.T, r map[string]any) Keys {
	t.Helper()
	k, err := Compute(r)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func set(r map[string]any, block, field string, v any) map[string]any {
	n, _ := jcs.Normalize(r)
	out := n.(map[string]any)
	out[block].(map[string]any)[field] = v
	return out
}

func TestKeysStable(t *testing.T) {
	if a, b := mustKeys(t, record()), mustKeys(t, record()); a != b {
		t.Fatalf("keys differ for the same record: %v %v", a, b)
	}
}

func TestOutputIdenticalServingChangesConfigNotSystem(t *testing.T) {
	base := mustKeys(t, record())
	k := mustKeys(t, set(record(), "serving", "max_num_batched_tokens", 2048))
	if k.System != base.System {
		t.Error("an output-identical serving field changed system_key")
	}
	if k.Config == base.Config || k.Time == base.Time {
		t.Error("an output-identical serving field did not change config_key and time_key")
	}
}

func TestOutputChangingFieldsChangeSystem(t *testing.T) {
	base := mustKeys(t, record())
	for _, c := range []struct {
		block, field string
		v            any
	}{
		{"serving", "quantisation", "fp8"},
		{"serving", "engine", "sglang"},
		{"harness", "thinking", "high"},
		{"harness", "version", "19.3.0"},
		{"run", "model", "other"},
	} {
		k := mustKeys(t, set(record(), c.block, c.field, c.v))
		if k.System == base.System {
			t.Errorf("%s.%s did not change system_key", c.block, c.field)
		}
	}
}

func TestRunSpecificHarnessFields(t *testing.T) {
	base := mustKeys(t, record())
	k := mustKeys(t, set(record(), "harness", "profile_files", []any{}))
	if k != base {
		t.Error("profile_files changed a key")
	}
	k = mustKeys(t, set(record(), "harness", "argv", []any{"/opt/omp/bin/omp"}))
	if k.System != base.System {
		t.Error("argv changed system_key")
	}
	if k.Config == base.Config {
		t.Error("argv did not change config_key")
	}
}

func TestTimeKeyOnly(t *testing.T) {
	base := mustKeys(t, record())
	for _, c := range []struct {
		block, field string
		v            any
	}{
		{"environment", "isolation", "sandbox"},
		{"environment", "limits", map[string]any{"cpu": 8}},
		{"environment", "toolchain_digest", "sha256:other"},
		{"versions", "task_version", "sha256:bb"},
		{"hosts", "build", map[string]any{"alias": "build-01", "cpu": "other"}},
		{"prompt", "delivery", "hc-send-notes-off"},
		{"times", "watchdog", map[string]any{"stall_window_s": 60}},
		{"run", "labels", map[string]any{"supply_chain": "agent-loopback/1"}},
	} {
		k := mustKeys(t, set(record(), c.block, c.field, c.v))
		if k.System != base.System || k.Config != base.Config {
			t.Errorf("%s.%s changed system_key or config_key", c.block, c.field)
		}
		if k.Time == base.Time {
			t.Errorf("%s.%s did not change time_key", c.block, c.field)
		}
	}
}

func TestTaskVersion(t *testing.T) {
	m := map[string]any{"prompt_sha256": "p", "starter_tree_sha256": "s",
		"environment":       map[string]any{"node": "22.23.1", "chromium": "156", "runtime_digest": "sha256:r"},
		"hidden_set_sha256": "h1", "starter_bytes": 1}
	a, err := TaskVersion(m)
	if err != nil {
		t.Fatal(err)
	}
	m["hidden_set_sha256"] = "h2"
	m["starter_bytes"] = 2
	b, _ := TaskVersion(m)
	if a != b {
		t.Error("hidden_set_sha256 or starter_bytes changed task_version")
	}
	m["prompt_sha256"] = "p2"
	c, _ := TaskVersion(m)
	if c == a {
		t.Error("prompt_sha256 did not change task_version")
	}
	// The value is the JCS hash of the three fields.
	want, _ := jcs.SHA256Key(map[string]any{"prompt_sha256": "p", "starter_tree_sha256": "s",
		"environment": map[string]any{"chromium": "156", "node": "22.23.1", "runtime_digest": "sha256:r"}})
	if a != want {
		t.Errorf("task_version %s want %s", a, want)
	}
}

func TestAuditTimingProtocolIsOptIn(t *testing.T) {
	labels := map[string]any{}
	record := map[string]any{"run": map[string]any{"labels": labels}}
	if _, ok := Protocol(record)["integrity_audit"]; ok {
		t.Fatal("the legacy protocol acquired an audit flag")
	}
	labels["integrity_audit"] = "strace/1"
	if got := Protocol(record)["integrity_audit"]; got != "strace/1" {
		t.Fatalf("the audited timing protocol lost its version: %v", got)
	}
}
