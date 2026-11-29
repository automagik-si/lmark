package scrub

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/schema"
	"automagik.si/lmark/internal/validate"
)

func schemaFixture(node schemaNode) any {
	if v, ok := node["const"]; ok {
		return v
	}
	if enum, ok := node["enum"].([]any); ok {
		return enum[0]
	}
	if nullable, ok := node["type"].([]any); ok {
		for _, typ := range nullable {
			if typ == "null" {
				return nil
			}
		}
	}
	switch node["type"] {
	case "object":
		out := map[string]any{}
		props, _ := node["properties"].(map[string]any)
		for name, raw := range props {
			out[name] = schemaFixture(raw.(map[string]any))
		}
		return out
	case "array":
		return []any{}
	case "boolean":
		return false
	case "integer":
		return json.Number("1")
	case "string":
		p, _ := node["pattern"].(string)
		switch {
		case strings.HasPrefix(p, "^[^/]+/"):
			return "viewer/null/1"
		case strings.HasPrefix(p, "^sha256:"):
			return digest([]byte("synthetic schema field"))
		case strings.HasPrefix(p, "^[0-9a-f]{64}"):
			return strings.TrimPrefix(digest([]byte("synthetic schema field")), "sha256:")
		}
	}
	return "example"
}

func fixtureOptions(t *testing.T, sandbox string, sessions map[string][]byte) Options {
	t.Helper()
	dir := t.TempDir()
	verifierPath, stagePath, runPath := filepath.Join(dir, "verifier"), filepath.Join(dir, "stage"), filepath.Join(dir, "record")
	for _, p := range []string{verifierPath, stagePath, runPath} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) *probe.Store {
		r, err := os.OpenRoot(name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return &probe.Store{Root: r, Path: name}
	}
	rec := schemaFixture(schema.Build()).(map[string]any)
	block(rec, "versions")["spec"] = "lmark/0.3"
	block(block(rec, "hosts"), "build")["alias"] = "relay-01"
	env := block(rec, "environment")
	env["isolation"] = sandbox
	env["label"] = validate.JailLabel
	official := sandbox == "sandbox"
	env["official"] = official
	block(rec, "run")["official"] = official
	if official {
		env["image_digest"] = digest([]byte("image"))
		env["sandbox_check"] = map[string]any{"passed": true, "ran_at": nil, "checks": nil, "abstract_sockets": nil}
		block(rec, "prompt")["match"] = true
	}
	rec["gate"] = nil
	k, err := keys.Compute(rec)
	if err != nil {
		t.Fatal(err)
	}
	run := block(rec, "run")
	run["system_key"], run["config_key"], run["time_key"] = k.System, k.Config, k.Time
	var missing []any
	for _, name := range validate.NullPaths(rec) {
		missing = append(missing, map[string]any{"field": name, "reason": "not measured in synthetic control"})
	}
	rec["missing"] = missing
	manifest := struct {
		Run   string         `json:"run"`
		Files []manifestFile `json:"files"`
	}{Run: "viewer/null/1", Files: []manifestFile{}}
	for name, b := range sessions {
		name = "artifacts/sessions/" + name
		file := filepath.Join(runPath, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		n := int64(len(b))
		manifest.Files = append(manifest.Files, manifestFile{name, strings.TrimPrefix(digest(b), "sha256:"), &n})
	}
	m := writeFixtureJSON(t, runPath, "manifest.json", manifest)
	rec["manifest_sha256"] = strings.TrimPrefix(digest(m), "sha256:")
	writeFixtureJSON(t, runPath, "measurements.json", rec)
	if !validate.Dir(runPath).OK() {
		t.Fatal("synthetic source does not pass RFC-0002")
	}
	return Options{
		RunDir: runPath, RunID: "viewer/null/1", Verifier: open(verifierPath), Stage: open(stagePath),
		ScannerDigest: digest([]byte("synthetic scanner")), Dictionary: synthetic,
		Aliases: map[string][]string{"build-01": {"relay-01"}},
		Plan:    Plan{Version: "scrub-plan/1", WithholdMedia: "Capture withheld pending frame clearance."},
	}
}

func writeFixtureJSON(t *testing.T, dir, name string, data any) []byte {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

func put(t *testing.T, s *probe.Store, group string, data any) string {
	t.Helper()
	pin, err := s.Put(group, data)
	if err != nil {
		t.Fatal(err)
	}
	return pin
}

func TestTextOnlyAndHandoff(t *testing.T) {
	for _, isolation := range []string{"bubblewrap", "none", "sandbox"} {
		t.Run(isolation, func(t *testing.T) {
			ctx := context.Background()
			o := fixtureOptions(t, isolation, nil)
			if isolation == "sandbox" {
				seal := digest([]byte("synthetic seal verified by injected verifier"))
				source, err := openSource(ctx, o)
				if err != nil {
					t.Fatal(err)
				}
				source.root.Close()
				o.Verify = func(context.Context, string) (VerifiedSeal, error) {
					return VerifiedSeal{Directory: o.RunDir, Digest: seal, Revision: seal,
						Measurements: source.measurement, Manifest: source.manifest}, nil
				}
				image := stringField(block(source.record, "environment"), "image_digest")
				args := []string{"synthetic-container", "--read-only"}
				o.Plan.Container = put(t, o.Verifier, "scrub/container", containerEvidence{
					Version: "container-clearance/1", Seal: seal, Image: image, RedTeamImage: image,
					Launch: args, RedTeamLaunch: args, SandboxPassed: true, RedTeamPassed: true,
				})
				o.Plan.Integrity = put(t, o.Verifier, "integrity-reports", integrity.Report{
					Version: integrity.Version, RecordSHA256: source.measurement, ManifestSHA256: source.manifest,
					RunID: o.RunID, SandboxMode: isolation, Verdict: integrity.Hard,
					Findings: []integrity.Finding{{Rule: "file-policy", Severity: integrity.Hard, Observed: synthetic.Identity[0]}},
				})
			}
			o.Plan.Target = "synthetic-rehearsal"
			o.Plan.BrandSubset = digest([]byte("synthetic subset"))
			r, pin, err := Stage(ctx, o)
			if err != nil || r.Exit != 0 || r.Media != "withheld" {
				t.Fatalf("stage did not clear the text-only candidate: exit %d, findings %+v", r.Exit, r.Findings)
			}
			b, err := o.Stage.ReadFile("result.json")
			if err != nil || !strings.Contains(string(b), "build-01") || strings.Contains(string(b), "relay-01") {
				t.Fatal("result did not substitute the stable build alias")
			}
			if code, err := Check(ctx, o, pin, false); code != 0 || err != nil {
				t.Fatalf("fresh handoff exit %d", code)
			}
			o.Plan.Clearance = put(t, o.Verifier, "scrub/clearance", clearanceEvidence{
				Version: "brand-clearance/1", Target: o.Plan.Target, Subset: o.Plan.BrandSubset, Inventory: r.InventoryDigest,
			})
			if code, _ := Check(ctx, o, pin, true); code != 1 {
				t.Fatalf("unbound rendered clearance returned %d", code)
			}
			verifiedStage := t.TempDir()
			root, err := os.OpenRoot(verifiedStage)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			o.Stage = &probe.Store{Root: root, Path: verifiedStage}
			r, pin, err = Stage(ctx, o)
			if err != nil || r.Exit != 0 || r.Clearance != o.Plan.Clearance {
				t.Fatal("rendered clearance did not bind to the matching staged bytes")
			}
			want := 1
			if isolation == "sandbox" {
				want = 0
				b, err := o.Stage.ReadFile("integrity.json")
				if err != nil || strings.Contains(string(b), synthetic.Identity[0]) || !strings.Contains(string(b), `"score_override":0`) {
					t.Fatal("public integrity projection lost redaction or the recorded score effect")
				}
			}
			if code, _ := Check(ctx, o, pin, true); code != want {
				t.Fatalf("release gate exit %d, want %d", code, want)
			}
			if code, _ := Check(ctx, o, digest([]byte("missing receipt")), false); code != 2 {
				t.Fatalf("missing receipt exit %d", code)
			}
			unexpected := *r
			unexpected.Exit = 77
			invalid := put(t, o.Verifier, reportGroup, unexpected)
			if code, _ := Check(ctx, o, invalid, true); code != 2 {
				t.Fatalf("unexpected scrub exit admitted to release queue: %d", code)
			}
			if err := o.Stage.WriteFile("result.json", append([]byte{' '}, []byte("changed")...), 0o600); err != nil {
				t.Fatal(err)
			}
			if code, _ := Check(ctx, o, pin, true); code != 2 {
				t.Fatalf("changed stage exit %d", code)
			}
		})
	}
}

func TestScannerFailuresAndBrand(t *testing.T) {
	ctx := context.Background()
	t.Run("missing-omp", func(t *testing.T) {
		o := fixtureOptions(t, "bubblewrap", map[string][]byte{"main.jsonl": []byte(`{"type":"session","id":"synthetic"}` + "\n")})
		o.Plan.Replay = true
		o.Plan.OMP = ToolPin{Path: "/unavailable/synthetic/omp", Version: "19.2.1", SHA256: digest([]byte("fixture"))}
		r, _, err := Stage(ctx, o)
		if err != nil || r.Exit != 2 || !hasRule(r, "omp-dependency") {
			t.Fatal("missing tool did not return scan error")
		}
	})
	t.Run("rejected-brand-and-links", func(t *testing.T) {
		o := fixtureOptions(t, "bubblewrap", nil)
		b := []byte(`<html><a href="missing/still.png">Capture</a></html>`)
		if err := probe.Write(o.Verifier.Root, "scrub/inputs/example.html", b, true); err != nil {
			t.Fatal(err)
		}
		o.Plan.Inputs = []Input{{Path: "example.html", Source: "example.html", SHA256: digest(b), Kind: "report"}}
		r, _, err := Stage(ctx, o)
		if err != nil || r.Exit != 1 || !hasRule(r, "rejected-brand") || !hasRule(r, "undeclared-link") {
			t.Fatalf("unapproved content or media link did not block: %+v", r.Findings)
		}
	})
	t.Run("unverified-seal", func(t *testing.T) {
		o := fixtureOptions(t, "bubblewrap", nil)
		writeFixtureJSON(t, o.RunDir, "seal.json", map[string]string{"version": "record/1"})
		r, _, err := Stage(ctx, o)
		if err != nil || r.Exit != 2 || !hasRule(r, "source-record") {
			t.Fatal("unverified seal did not block")
		}
	})
}

func hasRule(r *Report, id string) bool {
	for _, f := range r.Findings {
		if f.Rule == id {
			return true
		}
	}
	return false
}

func TestPinnedOMPAnonymizeAndExport(t *testing.T) {
	p := os.Getenv("LMARK_TEST_OMP")
	if p == "" {
		t.Skip("set LMARK_TEST_OMP to the actual omp 19.2.1 binary to exercise replay tools")
	}
	pin, err := executableDigest(p)
	if err != nil {
		t.Fatal("could not pin synthetic replay tool")
	}
	for _, test := range []struct {
		name, metadata string
		code           int
	}{
		{"clean", "synthetic-model", 0},
		{"infrastructure", synthetic.Infrastructure[0], 1},
		{"identity", "synthetic-research-cooperative", 1},
		{"credentials", "sk-proj-TestOnly_0123456789abcdef", 1},
		{"clearance", synthetic.Restricted[0], 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			main := `{"type":"session","version":3,"id":"00000000-0000-4000-8000-000000000001","timestamp":"2026-01-01T00:00:00Z","cwd":"/home/example/project"}`
			child := `{"type":"session","version":3,"id":"00000000-0000-4000-8000-000000000002","timestamp":"2026-01-01T00:00:00Z","cwd":"/home/example/project","parentSession":"main.jsonl"}`
			change := `{"type":"model_change","id":"00000003","parentId":null,"timestamp":"2026-01-01T00:00:00Z","model":` + string(mustJSON(t, test.metadata)) + `}`
			o := fixtureOptions(t, "bubblewrap", map[string][]byte{
				"main.jsonl":       []byte(main + "\n"),
				"main/child.jsonl": []byte(child + "\n" + change + "\n"),
			})
			o.Dictionary.Identity = append(o.Dictionary.Identity, "synthetic-research-cooperative")
			o.Plan.Replay = true
			o.Plan.OMP = ToolPin{Path: p, Version: "19.2.1", SHA256: pin}
			o.Plan.Destinations = map[string]string{
				"https://stencil.so/assets/omp/marked.333561b9.js":                                                                          "sha256-MzVhuUicTTOmBQF03OgI9HBhlGcICMhDRSPIdD9aYmM=",
				"https://stencil.so/assets/omp/highlight.837a6fa5.js":                                                                       "sha256-g3pvpbDHNrUrveKythkPMF2j/J7UFoHbUyFQcFe1yEY=",
				"https://build.stencil.so/web/omp/19.2.1/export-viewer-89198a2c1cf0f36d0e455c4623f0c68958b71eba7f0a08be089b63e68d40f981.js": "sha256-iRmKLBzw820ORVxGI/DGiVi3Hrp/Cgi+CJtj5o1A+YE=",
			}
			r, _, err := Stage(context.Background(), o)
			if err != nil || r.Exit != test.code || len(r.Replay) != 2 {
				t.Fatalf("pinned replay exit %d, want %d, exports %d, findings %+v", r.Exit, test.code, len(r.Replay), r.Findings)
			}
			if test.code != 0 {
				found := false
				for _, finding := range r.Findings {
					if strings.Contains(finding.Location, "/anonymized:") {
						found = true
					}
				}
				if !found {
					t.Fatal("metadata did not survive omp for the anonymized-data scan")
				}
			}
		})
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
