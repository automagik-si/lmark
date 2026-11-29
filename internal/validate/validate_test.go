package validate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/schema"
)

// skeleton fills a value for a schema node: null where null is allowed, else the simplest valid value.
func skeleton(node map[string]any) any {
	if c, ok := node["const"]; ok {
		return c
	}
	if variants, ok := node["oneOf"].([]any); ok {
		return skeleton(variants[0].(map[string]any))
	}
	if e, ok := node["enum"].([]any); ok {
		for _, v := range e {
			if v == nil {
				return nil
			}
		}
		return e[0]
	}
	types := []string{}
	switch t := node["type"].(type) {
	case string:
		types = []string{t}
	case []any:
		for _, x := range t {
			types = append(types, x.(string))
		}
	}
	for _, t := range types {
		if t == "null" {
			return nil
		}
	}
	switch types[0] {
	case "object":
		out := map[string]any{}
		props, _ := node["properties"].(map[string]any)
		for k, v := range props {
			out[k] = skeleton(v.(map[string]any))
		}
		return out
	case "array":
		return []any{}
	case "string":
		p, _ := node["pattern"].(string)
		switch {
		case strings.HasPrefix(p, "^sha256:"):
			return "sha256:" + strings.Repeat("0", 64)
		case strings.HasPrefix(p, "^[0-9a-f]{64}"):
			return strings.Repeat("0", 64)
		case strings.HasPrefix(p, "^lmark/"):
			return "lmark/0.1"
		case strings.HasPrefix(p, "^[^/]+/"):
			return "01-viewer/null/1"
		case strings.HasPrefix(p, "^[a-z]+-"):
			return "build-01"
		}
		return "x"
	case "integer":
		return 1
	case "boolean":
		return false
	}
	return nil
}

func goodRecord(t *testing.T) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(schema.JSON(), &doc); err != nil {
		t.Fatal(err)
	}
	rec := skeleton(doc).(map[string]any)
	env := rec["environment"].(map[string]any)
	env["isolation"], env["official"], env["label"] = "bubblewrap", false, JailLabel
	rec["run"].(map[string]any)["official"] = false
	n, _ := jcs.Normalize(rec)
	rec = n.(map[string]any)
	var missing []any
	for _, p := range NullPaths(rec) {
		missing = append(missing, map[string]any{"field": p, "reason": "test"})
	}
	rec["missing"] = missing
	setKeys(t, rec)
	return rec
}

func setKeys(t *testing.T, rec map[string]any) {
	t.Helper()
	k, err := keys.Compute(rec)
	if err != nil {
		t.Fatal(err)
	}
	run := rec["run"].(map[string]any)
	run["system_key"], run["config_key"], run["time_key"] = k.System, k.Config, k.Time
}

func writeRun(t *testing.T, rec map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "artifacts"), 0o755); err != nil {
		t.Fatal(err)
	}
	art := []byte("hello\n")
	if err := os.WriteFile(filepath.Join(dir, "artifacts/a.txt"), art, 0o644); err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(art)
	man, _ := json.Marshal(map[string]any{"run": rec["run"].(map[string]any)["id"], "files": []any{
		map[string]any{"path": "artifacts/a.txt", "sha256": hex.EncodeToString(s[:]), "bytes": len(art), "kind": "log"}}})
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), man, 0o644); err != nil {
		t.Fatal(err)
	}
	ms := sha256.Sum256(man)
	rec["manifest_sha256"] = hex.EncodeToString(ms[:])
	data, _ := json.MarshalIndent(rec, "", " ")
	if err := os.WriteFile(filepath.Join(dir, "measurements.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func failed(r Result) []int {
	var out []int
	for _, c := range r {
		if !c.OK {
			out = append(out, c.N)
		}
	}
	return out
}

func expectOnly(t *testing.T, r Result, n int) {
	t.Helper()
	f := failed(r)
	if len(f) != 1 || f[0] != n {
		t.Fatalf("want only check %d to fail, got %v:\n%s", n, f, r)
	}
}

func TestGoodRecordPasses(t *testing.T) {
	r := Dir(writeRun(t, goodRecord(t)))
	if !r.OK() {
		t.Fatalf("good record failed:\n%s", r)
	}
}

func TestCheck1Schema(t *testing.T) {
	rec := goodRecord(t)
	rec["harness"].(map[string]any)["surprise"] = true
	setKeys(t, rec)
	expectOnly(t, Dir(writeRun(t, rec)), 1)
}

func TestCheck2Manifest(t *testing.T) {
	dir := writeRun(t, goodRecord(t))
	if err := os.WriteFile(filepath.Join(dir, "artifacts/a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expectOnly(t, Dir(dir), 2)
	if err := os.Rename(filepath.Join(dir, "artifacts/a.txt"), filepath.Join(dir, "a.txt.aside")); err != nil {
		t.Fatal(err)
	}
	expectOnly(t, Dir(dir), 2)
}

func TestCheck3Keys(t *testing.T) {
	rec := goodRecord(t)
	rec["serving"].(map[string]any)["quantisation"] = "nvfp4"
	rec["missing"] = dropField(rec["missing"].([]any), "serving.quantisation")
	expectOnly(t, Dir(writeRun(t, rec)), 3)
}

func dropField(l []any, f string) []any {
	var out []any
	for _, e := range l {
		if e.(map[string]any)["field"] != f {
			out = append(out, e)
		}
	}
	return out
}

func TestCheck4NullRule(t *testing.T) {
	rec := goodRecord(t)
	rec["missing"] = dropField(rec["missing"].([]any), "times.t0")
	expectOnly(t, Dir(writeRun(t, rec)), 4)
	// A parent entry covers its children, and both index styles are accepted.
	rec = goodRecord(t)
	rec["harness"].(map[string]any)["argv"] = []any{"a", nil}
	rec["missing"] = append(dropField(rec["missing"].([]any), "harness.argv"),
		map[string]any{"field": "harness.argv.1", "reason": "test"})
	setKeys(t, rec)
	if r := Dir(writeRun(t, rec)); !r.OK() && len(failed(r)) != 1 {
		t.Fatalf("dotted index not accepted:\n%s", r)
	}
	rec["missing"] = append(dropField(rec["missing"].([]any), "harness.argv.1"),
		map[string]any{"field": "harness", "reason": "test"})
	r := Dir(writeRun(t, rec))
	for _, c := range r {
		if c.N == 4 && !c.OK {
			t.Fatalf("parent entry did not cover a child null:\n%s", r)
		}
	}
}

func TestCheck5Label(t *testing.T) {
	rec := goodRecord(t)
	rec["environment"].(map[string]any)["label"] = "sandboxed"
	setKeys(t, rec)
	expectOnly(t, Dir(writeRun(t, rec)), 5)
}

func TestCheck6Official(t *testing.T) {
	rec := goodRecord(t)
	env := rec["environment"].(map[string]any)
	env["isolation"], env["official"] = "sandbox", true
	rec["run"].(map[string]any)["official"] = true
	setKeys(t, rec)
	expectOnly(t, Dir(writeRun(t, rec)), 6)
	rec["prompt"].(map[string]any)["match"] = true
	rec["missing"] = dropField(rec["missing"].([]any), "prompt.match")
	setKeys(t, rec)
	if r := Dir(writeRun(t, rec)); !r.OK() {
		t.Fatalf("official sandbox run with prompt.match true failed:\n%s", r)
	}
}

func TestNormalizePath(t *testing.T) {
	for in, want := range map[string]string{
		"a.b.3.c": "a.b[3].c", "a.b[3].c": "a.b[3].c", "a.0.1": "a[0][1]", "telemetry.requests.items.12": "telemetry.requests.items[12]",
		"serving.max_model_len": "serving.max_model_len",
	} {
		if got := NormalizePath(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}
