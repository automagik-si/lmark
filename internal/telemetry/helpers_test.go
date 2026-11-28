package telemetry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// ---- a small JSON Schema checker for the subset the measurements/1 schema uses (type, properties, required,
// additionalProperties false, patternProperties, items, enum, const, minimum, maximum, pattern). Test-only.

func schemaErrors(schema map[string]any, v any, path string) []string {
	var errs []string
	if types, ok := schema["type"]; ok {
		var ts []string
		switch t := types.(type) {
		case string:
			ts = []string{t}
		case []any:
			for _, x := range t {
				ts = append(ts, x.(string))
			}
		}
		okType := false
		for _, t := range ts {
			if jsonType(v, t) {
				okType = true
			}
		}
		if !okType {
			return []string{fmt.Sprintf("%s: type %T not in %v", path, v, ts)}
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if fmt.Sprint(e) == fmt.Sprint(v) {
				found = true
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: %v not in enum", path, v))
		}
	}
	if n, ok := v.(float64); ok {
		if m, ok := schema["minimum"].(float64); ok && n < m {
			errs = append(errs, fmt.Sprintf("%s: %v < minimum %v", path, n, m))
		}
		if m, ok := schema["maximum"].(float64); ok && n > m {
			errs = append(errs, fmt.Sprintf("%s: %v > maximum %v", path, n, m))
		}
	}
	if s, ok := v.(string); ok {
		if p, ok := schema["pattern"].(string); ok && !regexp.MustCompile(p).MatchString(s) {
			errs = append(errs, fmt.Sprintf("%s: %q does not match %s", path, s, p))
		}
	}
	switch x := v.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		pprops, _ := schema["patternProperties"].(map[string]any)
		for _, r := range asStrings(schema["required"]) {
			if _, ok := x[r]; !ok {
				errs = append(errs, fmt.Sprintf("%s: required %q missing", path, r))
			}
		}
		for k, val := range x {
			if ps, ok := props[k].(map[string]any); ok {
				errs = append(errs, schemaErrors(ps, val, path+"."+k)...)
				continue
			}
			matched := false
			for pat, ps := range pprops {
				if regexp.MustCompile(pat).MatchString(k) {
					matched = true
					errs = append(errs, schemaErrors(ps.(map[string]any), val, path+"."+k)...)
				}
			}
			if !matched && schema["additionalProperties"] == false {
				errs = append(errs, fmt.Sprintf("%s: additional property %q", path, k))
			}
		}
	case []any:
		if is, ok := schema["items"].(map[string]any); ok {
			for i, e := range x {
				errs = append(errs, schemaErrors(is, e, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	}
	return errs
}

func asStrings(v any) []string {
	var out []string
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			out = append(out, x.(string))
		}
	}
	return out
}

func jsonType(v any, t string) bool {
	switch t {
	case "null":
		return v == nil
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == float64(int64(f))
	}
	return false
}

// checkBlock validates a block against the telemetry schema and the null rule: every null has exactly one
// missing entry, no entry is the "not measured" fallback, and every missing entry points at a null.
func checkBlock(t *testing.T, block, missing json.RawMessage) (map[string]any, []Missing) {
	t.Helper()
	raw, err := os.ReadFile("testdata/telemetry.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	var b map[string]any
	if err := json.Unmarshal(block, &b); err != nil {
		t.Fatal(err)
	}
	for _, e := range schemaErrors(schema, b, "telemetry") {
		t.Errorf("schema: %s", e)
	}
	var ms []Missing
	if err := json.Unmarshal(missing, &ms); err != nil {
		t.Fatal(err)
	}
	nulls := map[string]bool{}
	collectNulls(b, "telemetry", true, nulls)
	seen := map[string]bool{}
	for _, m := range ms {
		if seen[m.Field] {
			t.Errorf("missing: duplicate %s", m.Field)
		}
		seen[m.Field] = true
		if !nulls[m.Field] {
			t.Errorf("missing: %s is not null in the block", m.Field)
		}
		if m.Reason == "" || m.Reason == "not measured" {
			t.Errorf("missing: %s has no specific reason (%q)", m.Field, m.Reason)
		}
	}
	for p := range nulls {
		if !seen[p] {
			t.Errorf("null without a missing entry: %s", p)
		}
	}
	return b, ms
}

func collectNulls(v any, path string, top bool, out map[string]bool) {
	switch x := v.(type) {
	case nil:
		out[path] = true
	case map[string]any:
		for k, e := range x {
			if top && (k == "sources" || k == "cross_checks") {
				continue
			}
			collectNulls(e, path+"."+k, false, out)
		}
	case []any:
		for i, e := range x {
			collectNulls(e, fmt.Sprintf("%s[%d]", path, i), false, out)
		}
	}
}

func get(m map[string]any, path string) any {
	var cur any = m
	for _, p := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

// ---- synthetic run directories

type fixture struct {
	t      *testing.T
	dir    string
	t0     float64
	tEnd   float64
	off    float64 // container clock - host clock
	lines  []string
	logs   []string
	relay  []string
	nvidia []string
}

func newFixture(t *testing.T, t0, wall float64) *fixture {
	dir := t.TempDir()
	if err := ensureDirs(dir); err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, dir: dir, t0: t0, tEnd: t0 + wall, off: 0.004}
}

func (f *fixture) write(rel string, content string) {
	f.t.Helper()
	p := filepath.Join(f.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func jsonLine(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// sample appends one scraper line at host time th (written in container time).
func (f *fixture) sample(th float64, full bool, v map[string]float64) {
	rec := map[string]any{"t": th + f.off, "d": 12.0, "v": v}
	if full {
		rec["full"] = true
	}
	f.lines = append(f.lines, jsonLine(rec))
}

func (f *fixture) scrapeErr(th float64, msg string) {
	f.lines = append(f.lines, jsonLine(map[string]any{"t": th + f.off, "err": msg}))
}

func (f *fixture) nvidiaRow(th float64, idx int, w float64) {
	ts := fromEpoch(th + f.off).Format("2006/01/02 15:04:05.000")
	f.nvidia = append(f.nvidia, fmt.Sprintf("%s, %d, %.2f W, 15350 MiB, 0 %%", ts, idx, w))
}

func (f *fixture) logLine(th float64, text string) {
	f.logs = append(f.logs, fmt.Sprintf("%.3f %s", th, text))
}

func (f *fixture) relayEv(v map[string]any) { f.relay = append(f.relay, jsonLine(v)) }

func systemd(pid, inv string) map[string]string {
	return map[string]string{"NRestarts": "0", "ExecMainPID": pid, "MainPID": pid, "InvocationID": inv,
		"ActiveState": "active", "SubState": "running", "Result": "success", "LoadState": "loaded",
		"ActiveEnterTimestamp": "@1795883204"}
}

// finish writes collectors.json and the raw files.
func (f *fixture) finish(sysStart, sysStop map[string]string, relayCopied bool) {
	snap := func(t float64, sd map[string]string) snapshot {
		return snapshot{T: t, Clock: &clockInfo{OffsetS: f.off, RTTS: 0.0014}, Info: &probeInfo{Hostname: "gpu-workbench", Systemd: sd}}
	}
	meta := collectorsMeta{Version: 1, RunID: "test/run/1", Procs: map[string]procMeta{},
		Started: &startedMeta{T: isoS(f.t0 - 2), Snapshot: snap(f.t0-2, sysStart)},
		Stopped: &stoppedMeta{T: isoS(f.tEnd + 1), Snapshot: snap(f.tEnd+2, sysStop),
			Relay: relayCopy{Copied: relayCopied}}}
	if !relayCopied {
		meta.Stopped.Relay.Reason = "no relay log at /x/relay.jsonl (the running relay does not log; see README.md, The relay)"
	}
	if err := writeJSON(filepath.Join(f.dir, ArtifactCollectors), meta); err != nil {
		f.t.Fatal(err)
	}
	f.write(ArtifactMetrics, strings.Join(f.lines, "\n")+"\n")
	f.write(ArtifactNvidia, "timestamp, index, power.draw [W], memory.used [MiB], utilization.gpu [%]\n"+
		strings.Join(f.nvidia, "\n")+"\n")
	f.write(ArtifactEngineStream, strings.Join(f.logs, "\n")+"\n")
	if relayCopied {
		f.write(ArtifactRelayLog, strings.Join(f.relay, "\n")+"\n")
	}
}

func (f *fixture) baseline(w0, w1 float64) {
	if err := writeJSON(filepath.Join(f.dir, ArtifactBaseline), baselineFile{Version: 1, DurationS: 60, Idle: true,
		Cards: []baselineCard{{Index: 0, MeanW: ptr(w0), Samples: 60}, {Index: 1, MeanW: ptr(w1), Samples: 60}}}); err != nil {
		f.t.Fatal(err)
	}
}

// ---- synthetic omp sessions

type sessWriter struct{ lines []string }

func ms(t float64) int64 { return int64(t * 1000) }

func isoMS(t float64) string { return fromEpoch(t).Format("2006-01-02T15:04:05.000Z") }

func newSession(id string, t float64, extra ...map[string]any) *sessWriter {
	s := &sessWriter{}
	s.add(map[string]any{"type": "session", "version": 3, "id": id, "timestamp": isoMS(t), "cwd": "/w"})
	for _, e := range extra {
		s.add(e)
	}
	return s
}

func (s *sessWriter) add(v map[string]any) { s.lines = append(s.lines, jsonLine(v)) }

func (s *sessWriter) user(t float64, text string) {
	s.add(map[string]any{"type": "message", "timestamp": isoMS(t), "message": map[string]any{"role": "user",
		"content": []map[string]any{{"type": "text", "text": text}}, "timestamp": ms(t)}})
}

// assistant: request start, ttft and duration in seconds, usage (uncached input, cached, output, reasoning<0 = absent).
func (s *sessWriter) assistant(start, ttft, dur float64, id string, input, cached, output, reasoning int) {
	u := map[string]any{"input": input, "output": output, "cacheRead": cached, "cacheWrite": 0,
		"totalTokens": input + cached + output, "cost": map[string]any{"total": 0}}
	if reasoning >= 0 {
		u["reasoningTokens"] = reasoning
	}
	s.add(map[string]any{"type": "message", "timestamp": isoMS(start + dur), "message": map[string]any{
		"role": "assistant", "usage": u, "stopReason": "toolUse", "timestamp": ms(start), "responseId": id,
		"duration": dur * 1000, "ttft": ttft * 1000, "completedAt": ms(start + dur),
		"contextSnapshot": map[string]any{"promptTokens": input + cached}}})
}

func (s *sessWriter) tool(start, end float64, id string) {
	s.add(map[string]any{"type": "custom", "customType": "tool_execution_start", "timestamp": isoMS(start),
		"data": map[string]any{"toolCallId": id, "toolName": "bash", "startedAt": isoMS(start)}})
	s.add(map[string]any{"type": "message", "timestamp": isoMS(end), "message": map[string]any{"role": "toolResult",
		"toolCallId": id, "toolName": "bash", "timestamp": ms(end), "isError": false}})
}

func (s *sessWriter) modelUsage(end, dur, ttft float64, purpose string, input, cached, output int) {
	s.add(map[string]any{"type": "model_usage", "timestamp": isoMS(end), "purpose": purpose, "duration": dur * 1000,
		"ttft": ttft * 1000, "stopReason": "stop", "usage": map[string]any{"input": input, "output": output,
			"cacheRead": cached, "cacheWrite": 0, "cost": map[string]any{"total": 0}}})
}

func (s *sessWriter) save(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(s.lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func keysOf(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

var testT0 = float64(time.Date(2026, 11, 28, 18, 0, 0, 0, time.UTC).Unix())

func offConfig() Config {
	c := DefaultConfig()
	c.HostKernelLog = "off"
	c.Remote = "local"
	return c
}
