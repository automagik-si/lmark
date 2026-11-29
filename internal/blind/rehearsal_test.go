package blind

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/scrub"
	"automagik.si/lmark/internal/validate"
	"github.com/klauspost/compress/zstd"
)

// This optional ship control imports three prior private jailed records. All
// modified artifacts are synthesized in a new verifier with a fresh local key.
func TestSignedBlindCLI(t *testing.T) {
	base := os.Getenv("LMARK_BLIND_REHEARSAL")
	if base == "" {
		t.Skip("set LMARK_BLIND_REHEARSAL and the three LMARK_BLIND_SOURCE variables for the private signed CLI rehearsal")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(base, "verifier")
	plans := filepath.Join(store, "blind", "plans")
	must(t, os.MkdirAll(plans, 0o700))
	must(t, os.MkdirAll(filepath.Join(base, "runs"), 0o700))
	must(t, os.MkdirAll(filepath.Join(base, "jails"), 0o700))
	must(t, record.SetupSigning(store))
	binary := filepath.Join(repo, "bin", "lmark")
	const fixture = "fixtures/methodology.md"
	common, err := os.ReadFile(filepath.Join(repo, "tasks", "01-viewer", "starter", fixture))
	must(t, err)
	frame := image.NewRGBA(image.Rect(0, 0, 2, 2))
	frame.Set(0, 0, color.RGBA{R: 187, G: 17, B: 91, A: 255})
	var framePNG bytes.Buffer
	must(t, png.Encode(&framePNG, frame))
	const filename = "ax-private-filename.js"
	const original = "const label = 'Aurora';\r\n// ax-private-comment\r\nexport { label }; // </side>\r\n"
	controls := map[string][]byte{
		filename:              []byte(original),
		fixture:               common,
		"README.md":           []byte("# Viewer\nax-private-readme\nCo-authored-by: ax-private-coauthor <madeup@example.test>\nUseful text.\n"),
		"lmark.json":          []byte(`{"install":"npm ci","build":"npm run ax-private-command","test":"npm test","serve":"npm start","port":0,"entry":"/","private":"ax-private-manifest-key"}`),
		"capture/frame.png":   framePNG.Bytes(),
		"capture/example.vtt": []byte("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nax-private-caption\n"),
		".git/config":         []byte("ax-private-git"),
	}
	first := signedControl(t, base, store, os.Getenv("LMARK_BLIND_SOURCE_A"), controls, true)
	second := signedControl(t, base, store, os.Getenv("LMARK_BLIND_SOURCE_B"), map[string][]byte{
		"app.js": []byte("const name = 'Kestrel';\n"),
	}, false)
	third := signedControl(t, base, store, os.Getenv("LMARK_BLIND_SOURCE_C"), map[string][]byte{
		"readme.md": []byte("The menu contains ax-hidden-fixture-sentinel.\n"),
	}, false)

	run := func(name string, want int, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(binary, append(args, "--verifier-root", store)...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "LMARK_REPO="+repo, "LMARK_RUN_STORE="+filepath.Join(base, "runs"),
			"LMARK_JAIL_ROOT="+filepath.Join(base, "jails"))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		must(t, os.WriteFile(filepath.Join(base, name+".stdout"), out, 0o600))
		must(t, os.WriteFile(filepath.Join(base, name+".stderr"), stderr.Bytes(), 0o600))
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("%s expected exit %d, got %v (%s)", name, want, err, stderr.String())
		}
		return out
	}
	for _, id := range []string{first, second, third} {
		run("verify-"+filepath.Base(id), 0, "verify", id)
	}
	plan := Plan{Version: "blind-plan/1", Recipient: "w24-local-double", Rubric: "Compare the visible result.",
		Schema: json.RawMessage(`{"type":"object"}`), Settings: Settings{MaxOutputTokens: 256},
		Dictionary: scrub.Dictionary{
			Identity: []string{"ax-private-filename", "ax-private-comment", "ax-private-readme", "ax-private-command",
				"ax-private-result", "ax-private-caption", "ax-private-manifest-key", "ax-private-git"},
			Restricted: []string{"ax-hidden-fixture-sentinel"},
		}}
	writePlan := func(name string, runs ...RunPlan) {
		t.Helper()
		plan.Runs = runs
		writeJSON(t, filepath.Join(plans, name), plan)
	}
	writePlan("pair.json", RunPlan{ID: first, Required: []string{fixture}}, RunPlan{ID: second})
	writePlan("single.json", RunPlan{ID: first, Required: []string{fixture}})
	writePlan("hidden.json", RunPlan{ID: third})
	packagePin := func(name string, code int) string {
		return strings.TrimSpace(string(run("stage-"+name, code, "blind", "--plan", name+".json")))
	}
	pin := packagePin("pair", 0)
	single := packagePin("single", 0)
	fs, err := os.OpenRoot(store)
	must(t, err)
	defer fs.Close()
	verifier := &probe.Store{Root: fs, Path: store}
	bundle, err := readObject[Package](verifier, packages, pin, 16<<20)
	must(t, err)
	one, err := readObject[Package](verifier, packages, single, 16<<20)
	must(t, err)
	if bundle.Sides[0].Handle == one.Sides[0].Handle || bundle.Sides[0].Handle == bundle.Sides[1].Handle {
		t.Fatal("handles must be fresh across comparisons and sides")
	}
	handoff := func(label, selected, id string, code int) []byte {
		t.Helper()
		return run(label, code, "blind", "handoff", "--recipient", plan.Recipient, "--order", selected, id)
	}
	handoff("handoff-single", "A", single, 0)
	var actual = map[string]request{}
	var contents = map[string][]byte{}
	for _, order := range []string{"AB", "BA"} {
		received := handoff("handoff-"+order, order, pin, 0)
		rec, err := readObject[receipt](verifier, receipts, bundle.Orders[order], 16<<20)
		must(t, err)
		body, err := fs.ReadFile(objectPath(bodies, rec.Body.Digest))
		must(t, err)
		sink, err := fs.ReadFile(objectPath("blind/local-double", strings.TrimSpace(string(received))))
		must(t, err)
		if !bytes.Equal(body, sink) || probe.Digest(body) != rec.Body.Digest {
			t.Fatal("local double received different bytes")
		}
		var req request
		must(t, json.Unmarshal(body, &req))
		if len(req.Sides) != 2 || req.Sides[0].Side != "A" || req.Sides[1].Side != "B" || len(req.Tools) != 0 {
			t.Fatal("unexpected judge request shape")
		}
		for _, leak := range []string{"ax-private", "ax-hidden", "co-authored-by", "frame.png", "example.vtt", ".git/config", first,
			"system_key", "measurements_sha256", "fixture_digest", "hidden.", "recorded_at", "wall_s", "served_by"} {
			if strings.Contains(strings.ToLower(string(body)), strings.ToLower(leak)) {
				t.Fatalf("private surface present in %s: %s", order, leak)
			}
		}
		actual[order], contents[order] = req, body
	}
	a := actual["AB"].Sides[0]
	if actual["BA"].Sides[1].Handle != a.Handle || actual["BA"].Sides[0].Handle != actual["AB"].Sides[1].Handle ||
		a.Manifest == nil || a.Manifest.Build != "[redacted]" || a.Result.Gate != "fail" || a.Result.Execution[0].ID != "A/observation-1" ||
		actual["BA"].Sides[1].Result.Execution[0].ID != "B/observation-1" {
		t.Fatal("swapped order lost its matching content, side evidence or manifest masking")
	}
	inv, err := readObject[inventory](verifier, inventories, bundle.Sides[0].Inventory, 16<<20)
	must(t, err)
	if !slices.ContainsFunc(inv.Omissions, func(o omission) bool { return o.Path == "capture/frame.png" && o.Reason == mediaReason }) ||
		!slices.ContainsFunc(inv.Omissions, func(o omission) bool { return o.Path == "capture/example.vtt" && o.Reason == mediaReason }) {
		t.Fatal("private inventory lacks frame and caption withholding")
	}
	var visible string
	for _, file := range a.Source {
		if inv.Lines[file.Path].Original == filename {
			visible = file.Path
			if file.Lines[1].Text != "[redacted]\r\n" || file.Lines[2].Text != "export { label }; // </side>\r\n" {
				t.Fatal("comment masking changed source line boundaries or delimiter text")
			}
		}
	}
	if visible == "" || visible == filename || !bytes.Contains(contents["AB"], []byte("Aurora")) ||
		!slices.ContainsFunc(a.Source, func(f sourceFile) bool { return f.Path == fixture }) {
		t.Fatal("neutral filename or clean pinned fixture control missing")
	}
	cited := run("citation", 0, "blind", "cite", "--recipient", plan.Recipient, "--order", "AB", "--side", "A", "--path", visible, "--line", "3", pin)
	var location Citation
	must(t, json.Unmarshal(cited, &location))
	if location.Path != filename || location.Digest != probe.Digest([]byte(original)) || location.First != 3 ||
		location.Revision != bundle.Sides[0].Source.Revision {
		t.Fatal("cited source location does not round trip")
	}

	blocked := packagePin("hidden", 1)
	handoff("hidden-blocked", "A", blocked, 2)
	rec, err := readObject[receipt](verifier, receipts, bundle.Orders["BA"], 16<<20)
	must(t, err)
	testMutation := func(object, scenario string, replacement []byte) {
		t.Helper()
		path := filepath.Join(store, object)
		must(t, os.Rename(path, path+".control-original"))
		if replacement != nil {
			must(t, os.WriteFile(path, replacement, 0o600))
		}
		handoff(scenario, "AB", pin, 2)
		if replacement != nil {
			must(t, os.Rename(path, path+".control-changed"))
		}
		must(t, os.Rename(path+".control-original", path))
	}
	testMutation(objectPath(bodies, rec.Body.Digest), "changed-other-order-blocked", append(slices.Clone(contents["BA"]), '\n'))
	// Move aside controls must stay outside the content-addressed namespace
	// for the missing file check to match the handoff's declared pin.
	testMutation(objectPath(receipts, bundle.Orders["AB"]), "missing-receipt-blocked", nil)
	run("recipient-blocked", 2, "blind", "handoff", "--recipient", "another-double", "--order", "AB", pin)
	handoff("restored-handoff", "AB", pin, 0)
	run("verify-original-after", 0, "verify", first)
	t.Logf("single, AB and BA passed. Six text markers absent, pinned Aurora fixture and cited line 3 preserved. Media withheld. Hidden fixture, changed BA body, missing receipt and wrong recipient blocked. Private evidence retained at %s", base)
}

func signedControl(t *testing.T, base, store, prior string, files map[string][]byte, seedResult bool) string {
	t.Helper()
	input, err := os.OpenRoot(prior)
	must(t, err)
	defer input.Close()
	raw, err := input.ReadFile("measurements.json")
	must(t, err)
	var measurements map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	must(t, dec.Decode(&measurements))
	id := measurements["run"].(map[string]any)["id"].(string)
	source := filepath.Join(base, "source-"+filepath.Base(id))
	must(t, os.MkdirAll(source, 0o700))
	var manifest struct {
		Run   string `json:"run"`
		Files []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
			Size   int64  `json:"bytes"`
		} `json:"files"`
	}
	raw, err = input.ReadFile("manifest.json")
	must(t, err)
	must(t, json.Unmarshal(raw, &manifest))
	must(t, os.MkdirAll(filepath.Join(source, "artifacts"), 0o700))
	archive := controlArchive(t, files)
	var gateBody []byte
	if seedResult {
		g := gate.Verdict{Version: gate.Version, Passed: false, Checks: map[string]gate.Check{}}
		for _, check := range gate.RequiredChecks() {
			g.Checks[check] = gate.Check{Status: "unverified", Reason: "synthetic control did not measure this check"}
		}
		labels := measurements["run"].(map[string]any)["labels"].(map[string]any)
		labels["ax-private-result-key"] = "ax-private-result-value"
		g.Checks["public.1440.http"] = gate.Check{Status: "fail", Reason: "synthetic failure", Observed: "ax-private-result-value"}
		g.Checks["hidden.1440.data"] = gate.Check{Status: "fail", Reason: "synthetic hidden failure"}
		measurements["gate"] = g
		gateBody, err = json.Marshal(g)
		must(t, err)
		manifest.Files = append(manifest.Files, struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
			Size   int64  `json:"bytes"`
		}{Path: gate.Evidence + "/verdict.json"})
	}
	for i := range manifest.Files {
		f := &manifest.Files[i]
		var data []byte
		switch f.Path {
		case probe.Archive:
			data = archive
		case gate.Evidence + "/verdict.json":
			data = gateBody
		default:
			data, err = input.ReadFile(f.Path)
			must(t, err)
		}
		f.Size, f.SHA256 = int64(len(data)), strings.TrimPrefix(probe.Digest(data), "sha256:")
		dest := filepath.Join(source, f.Path)
		must(t, os.MkdirAll(filepath.Dir(dest), 0o700))
		must(t, os.WriteFile(dest, data, 0o600))
	}
	manifestBytes := writeJSON(t, filepath.Join(source, "manifest.json"), manifest)
	measurements["manifest_sha256"] = strings.TrimPrefix(probe.Digest(manifestBytes), "sha256:")
	writeJSON(t, filepath.Join(source, "measurements.json"), measurements)
	checks := validate.Dir(source)
	if !checks.OK() {
		t.Fatalf("synthetic record failed validation: %+v", checks)
	}
	must(t, record.Publish(store, source, id, measurements))
	return id
}

func controlArchive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	z, err := zstd.NewWriter(&out, zstd.WithEncoderConcurrency(1))
	must(t, err)
	tarball := tar.NewWriter(z)
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		data := files[name]
		must(t, tarball.WriteHeader(&tar.Header{Name: name, Size: int64(len(data)), Mode: 0o600, Typeflag: tar.TypeReg}))
		_, err := io.Copy(tarball, bytes.NewReader(data))
		must(t, err)
	}
	must(t, tarball.Close())
	must(t, z.Close())
	return out.Bytes()
}

func writeJSON(t *testing.T, name string, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	must(t, err)
	must(t, os.WriteFile(name, raw, 0o600))
	return raw
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
