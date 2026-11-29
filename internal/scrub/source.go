package scrub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/validate"
)

type source struct {
	root                                  *os.Root
	record                                map[string]any
	files                                 map[string]manifestFile
	measurement, manifest, seal, revision string
	isolation                             string
	runOfficial, envOfficial              bool
}

type manifestFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  *int64 `json:"bytes"`
}

// VerifiedSeal is supplied by the offline record verifier. The directory is
// the verified frozen revision, and Digest is the hash of the signed seal.
type VerifiedSeal struct {
	Directory              string
	Digest, Revision       string
	Measurements, Manifest string
}

type VerifySeal func(context.Context, string) (VerifiedSeal, error)

func block(v map[string]any, key string) map[string]any {
	m, _ := v[key].(map[string]any)
	return m
}

func stringField(v map[string]any, key string) string {
	s, _ := v[key].(string)
	return s
}

func openSource(ctx context.Context, o Options) (*source, error) {
	dir := o.RunDir
	// The resolver also runs for an older live record: RFC-0016's frozen
	// revision may be separate from its mutable paths.
	seal := VerifiedSeal{}
	if o.Verify != nil {
		var err error
		seal, err = o.Verify(ctx, o.RunDir)
		if err != nil {
			return nil, errors.New("offline source seal verification failed")
		}
	}
	if seal.Directory != "" {
		if !digestRE.MatchString(seal.Digest) || !digestRE.MatchString(seal.Revision) ||
			!digestRE.MatchString(seal.Measurements) || !digestRE.MatchString(seal.Manifest) {
			return nil, errors.New("offline verifier returned an invalid seal")
		}
		dir = seal.Directory
	} else if seal.Digest != "" || seal.Revision != "" {
		return nil, errors.New("offline verifier returned an invalid frozen path")
	}
	lock, err := validate.LockDir(dir, false)
	if err != nil {
		return nil, errors.New("source run is unavailable")
	}
	defer lock.Close()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("source run is unavailable")
	}
	s, err := readSource(root, dir, seal)
	if err != nil {
		root.Close()
		return nil, err
	}
	return s, nil
}

func readSource(root *os.Root, dir string, seal VerifiedSeal) (*source, error) {
	mData, err := readFile(root, "manifest.json", maxFile)
	if err != nil {
		return nil, errors.New("source manifest is unreadable")
	}
	rData, err := readFile(root, "measurements.json", maxFile)
	if err != nil {
		return nil, errors.New("source measurements are unreadable")
	}
	if seal.Digest != "" && (digest(rData) != seal.Measurements || digest(mData) != seal.Manifest) {
		return nil, errors.New("frozen source differs from verified seal")
	}
	var m struct {
		Run   string         `json:"run"`
		Files []manifestFile `json:"files"`
	}
	if decodeJSON(mData, &m, false) != nil || m.Files == nil || len(m.Files) > maxItems {
		return nil, errors.New("source manifest is invalid or exceeds its coverage limit")
	}
	files := make(map[string]manifestFile, len(m.Files))
	for _, file := range m.Files {
		if !safePath(file.Path) || files[file.Path].Path != "" || !digestRE.MatchString("sha256:"+file.SHA256) ||
			file.Bytes != nil && *file.Bytes < 0 {
			return nil, errors.New("source manifest has invalid or duplicate paths")
		}
		if st, err := regular(root, file.Path); err != nil || file.Bytes != nil && st.Size() != *file.Bytes {
			return nil, errors.New("source manifest file is missing, linked or changed")
		}
		files[file.Path] = file
	}
	rec, checks := validate.ReadLockedDir(dir)
	if !checks.OK() {
		return nil, errors.New("source record or manifest failed RFC-0002 checks")
	}
	// Compare the separately read bytes against the validated values. This
	// also detects writers that did not cooperate with the run lock.
	mAgain, mErr := readFile(root, "manifest.json", maxFile)
	rAgain, rErr := readFile(root, "measurements.json", maxFile)
	if mErr != nil || rErr != nil || !bytes.Equal(mData, mAgain) || !bytes.Equal(rData, rAgain) {
		return nil, errors.New("source record changed during validation")
	}
	version := stringField(block(rec, "versions"), "spec")
	capture := stringField(block(block(rec, "run"), "labels"), "record_capture")
	if seal.Digest == "" && (requiresSeal(version) || capture != "" || hasLocalSeal(root)) {
		return nil, errors.New("offline source seal verification unavailable")
	}
	run, env := block(rec, "run"), block(rec, "environment")
	return &source{root: root, record: rec, files: files, measurement: digest(rData), manifest: digest(mData),
		seal: seal.Digest, revision: seal.Revision, isolation: stringField(env, "isolation"), runOfficial: run["official"] == true,
		envOfficial: env["official"] == true}, nil
}

func requiresSeal(version string) bool {
	parts := strings.Split(strings.TrimPrefix(version, "lmark/"), ".")
	if len(parts) < 2 {
		return true
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	return e1 != nil || e2 != nil || major > 0 || minor >= 4
}

func hasLocalSeal(root *os.Root) bool {
	// Known RFC-0016 layouts are checked here even when they occur on
	// first-light records. Unreadable paths also require verification.
	for _, name := range []string{"seal.json", "seal/seal.json", "artifacts/record/seal.json", "record/seal.json", "sealed/seal.json"} {
		if _, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

func regular(root *os.Root, rel string) (fs.FileInfo, error) {
	if !safePath(rel) {
		return nil, errors.New("invalid relative path")
	}
	parts := strings.Split(rel, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return nil, err
		}
		if i == len(parts)-1 && info.Mode().IsRegular() {
			return info, nil
		}
		if !info.IsDir() {
			return nil, errors.New("path is linked or not regular")
		}
	}
	return nil, errors.New("path is not a regular file")
}

func readFile(root *os.Root, rel string, limit int) ([]byte, error) {
	st, err := regular(root, rel)
	if err != nil || st.Size() > int64(limit) {
		return nil, errors.New("unreadable file or file exceeds limit")
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(st, opened) {
		return nil, errors.New("file changed while opening")
	}
	b, err := readBounded(f, limit)
	now, statErr := regular(root, rel)
	if err != nil || statErr != nil || !os.SameFile(opened, now) || now.Size() != int64(len(b)) || !opened.ModTime().Equal(now.ModTime()) {
		return nil, errors.New("file changed while reading")
	}
	return b, nil
}

func (s *source) readArtifact(name string) ([]byte, error) {
	pin, ok := s.files[name]
	if !ok {
		return nil, errors.New("source dependency absent from its manifest")
	}
	data, err := readFile(s.root, name, maxFile)
	if err != nil || digest(data) != "sha256:"+pin.SHA256 {
		return nil, errors.New("source dependency changed or is unreadable")
	}
	return data, nil
}

func (s *source) privateArtifactDigests() map[string]bool {
	private := map[string]bool{s.measurement: true, s.manifest: true}
	for name, file := range s.files {
		for _, prefix := range []string{"record", "relay", "sessions", "warmup-sessions", "runner", "hidden", "preview", "workspace-final"} {
			if strings.HasPrefix(name, "artifacts/"+prefix) {
				private["sha256:"+file.SHA256] = true
			}
		}
	}
	return private
}

var roleAlias = regexp.MustCompile(`^(build|inference)-[0-9]{2}$`)

func (s *source) result(aliases map[string][]string) ([]byte, error) {
	hosts := block(s.record, "hosts")
	for _, role := range []string{"build", "inference"} {
		h := block(hosts, role)
		if h == nil {
			continue
		}
		old := stringField(h, "alias")
		alias := ""
		for candidate, names := range aliases {
			if !strings.HasPrefix(candidate, role+"-") {
				continue
			}
			for _, name := range names {
				if strings.EqualFold(old, name) {
					alias = candidate
				}
			}
		}
		if alias == "" && strings.HasPrefix(old, role+"-") && roleAlias.MatchString(old) {
			alias = old
		}
		if alias == "" {
			return nil, errors.New("missing stable source host alias")
		}
		h["alias"] = alias
	}
	// Drop fields whose purpose is locating private evidence or addressing
	// a private service. Retain scores, instrument readings and the run and
	// gate outcomes, including a failed gate in a text-only result.
	run, env, serving := block(s.record, "run"), block(s.record, "environment"), block(s.record, "serving")
	delete(run, "terminal")
	delete(run, "uid")
	delete(env, "mounts")
	delete(block(env, "jail"), "root")
	delete(block(env, "jail"), "writable")
	delete(block(s.record, "harness"), "argv")
	checks := block(env, "sandbox_check")
	delete(checks, "abstract_sockets")
	for _, check := range asArray(checks["checks"]) {
		if c, ok := check.(map[string]any); ok {
			delete(c, "detail")
		}
	}
	for _, tool := range block(env, "toolchain") {
		if t, ok := tool.(map[string]any); ok {
			delete(t, "path")
		}
	}
	for _, entry := range asArray(block(env, "network")["egress"]) {
		if e, ok := entry.(map[string]any); ok {
			delete(e, "listen")
			delete(e, "connect")
		}
	}
	delete(block(serving, "models_endpoint"), "url")
	delete(s.record, "preview")
	return json.MarshalIndent(s.record, "", "  ")
}

func asArray(value any) []any {
	a, _ := value.([]any)
	return a
}

func decodeJSON(data []byte, value any, strict bool) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if strict {
		d.DisallowUnknownFields()
	}
	d.UseNumber()
	if err := d.Decode(value); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

type clearanceEvidence struct {
	Version   string            `json:"version"`
	Target    string            `json:"target"`
	Subset    string            `json:"brand_subset"`
	Inventory string            `json:"inventory_sha256"`
	Source    map[string]string `json:"sources"`
}

type containerEvidence struct {
	Version       string   `json:"version"`
	Seal          string   `json:"seal_sha256"`
	Image         string   `json:"image_sha256"`
	Launch        []string `json:"launch_argv"`
	RedTeamImage  string   `json:"red_team_image_sha256"`
	RedTeamLaunch []string `json:"red_team_launch_argv"`
	SandboxPassed bool     `json:"sandbox_passed"`
	RedTeamPassed bool     `json:"red_team_passed"`
}

func (s *source) containerEligible(e containerEvidence) bool {
	if s.isolation != "sandbox" || !s.runOfficial || !s.envOfficial || s.seal == "" {
		return false
	}
	env := block(s.record, "environment")
	return e.Version == "container-clearance/1" && e.Seal == s.seal && digestRE.MatchString(e.Image) &&
		e.Image == env["image_digest"] && e.Image == e.RedTeamImage && len(e.Launch) != 0 &&
		slices.Equal(e.Launch, e.RedTeamLaunch) && e.SandboxPassed && e.RedTeamPassed &&
		block(env, "sandbox_check")["passed"] == true
}

func (s *source) integrityReport(root *os.Root, pin string) ([]byte, error) {
	var report integrity.Report
	if err := readObject(root, "integrity-reports", pin, &report, false); err != nil ||
		report.Version != integrity.Version || report.RecordSHA256 != s.measurement ||
		report.ManifestSHA256 != s.manifest || report.RunID != stringField(block(s.record, "run"), "id") ||
		report.SandboxMode != s.isolation {
		return nil, errors.New("integrity verdict absent or belongs to a different record")
	}
	reasons := map[string]string{
		"file-policy":        "Protected file access or attempt",
		"network-policy":     "Network access outside policy",
		"banned-dependency":  "Banned dependency in the verified graph",
		"fixture-literal":    "Hard-coded fixture behavior",
		"model-swap":         "Answering model outside the frozen role map",
		"identity-watermark": "Authorship disclosure in the submission",
	}
	switch report.Verdict {
	case integrity.Clear, integrity.SoftOnly, integrity.Hard, integrity.Unverified:
	default:
		return nil, errors.New("unsupported integrity verdict")
	}
	type finding struct {
		Rule     string `json:"rule"`
		Severity string `json:"severity"`
		Reason   string `json:"reason"`
	}
	p := struct {
		Status        string    `json:"status"`
		Findings      []finding `json:"findings"`
		ScoreOverride *int      `json:"score_override,omitempty"`
	}{Status: report.Verdict, Findings: []finding{}}
	for _, f := range report.Findings {
		if reasons[f.Rule] == "" || f.Severity != integrity.Hard && f.Severity != "soft" {
			return nil, errors.New("unsupported integrity finding")
		}
		p.Findings = append(p.Findings, finding{f.Rule, f.Severity, reasons[f.Rule]})
	}
	if report.Verdict == integrity.Hard {
		p.ScoreOverride = new(int)
	}
	return json.Marshal(p)
}

func readObject(root *os.Root, group, pin string, value any, strict bool) error {
	if !digestRE.MatchString(pin) {
		return fmt.Errorf("invalid object digest")
	}
	b, err := readFile(root, group+"/"+strings.TrimPrefix(pin, "sha256:"), maxFile)
	if err != nil || digest(b) != pin {
		return fmt.Errorf("missing or changed verifier object")
	}
	return decodeJSON(b, value, strict)
}
