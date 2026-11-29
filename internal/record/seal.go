package record

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/validate"
)

type Seal struct {
	Version        string   `json:"version"`
	Run            string   `json:"run"`
	Measurements   string   `json:"measurements_sha256"`
	Manifest       string   `json:"manifest_sha256"`
	ChainHead      string   `json:"chain_head"`
	Entries        int      `json:"entries"`
	Coverage       Coverage `json:"coverage"`
	KeyFingerprint string   `json:"key_fingerprint"`
	Sandbox        string   `json:"sandbox"`
}

type manifestEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  *int64 `json:"bytes"`
	Kind   string `json:"kind,omitempty"`
}

type manifest struct {
	Run   string          `json:"run"`
	Files []manifestEntry `json:"files"`
}

type Verification struct {
	Run        string   `json:"run"`
	Revision   string   `json:"revision"`
	Sandbox    string   `json:"sandbox"`
	Reasons    []string `json:"reasons"`
	SealSHA256 string   `json:"seal_sha256"`
}

func (v Verification) OK() bool { return len(v.Reasons) == 0 }

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

var runPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*/[a-zA-Z0-9][a-zA-Z0-9._-]*/[1-9][0-9]*$`)

func revisionPath(verifier, run string) (string, error) {
	if !runPattern.MatchString(run) {
		return "", errors.New("invalid run ID")
	}
	return filepath.Join(verifier, "record-v1", filepath.FromSlash(run), "sealed"), nil
}

func confinedPath(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.ToSlash(filepath.Clean(name)) == name &&
		!strings.ContainsAny(name, "\\\x00")
}

func regular(root *os.Root, path string) (*os.File, error) {
	safe := errors.New("missing, non-regular or unconfined file")
	if !confinedPath(path) {
		return nil, safe
	}
	for prefix := filepath.Dir(path); prefix != "."; prefix = filepath.Dir(prefix) {
		info, err := root.Lstat(prefix)
		if err != nil || !info.IsDir() {
			return nil, safe
		}
	}
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, safe
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, safe
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		f.Close()
		return nil, safe
	}
	return f, nil
}

func readFile(root *os.Root, path string, limit int64) ([]byte, error) {
	f, err := regular(root, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("file unreadable or too large")
	}
	return raw, nil
}

const maxJSON = 64 << 20

func parseManifest(raw []byte, run string) (map[string]Ref, error) {
	var m manifest
	if decode(raw, &m) != nil || m.Run != run || m.Files == nil {
		return nil, errors.New("unsupported manifest or wrong run")
	}
	refs := make(map[string]Ref, len(m.Files))
	for _, f := range m.Files {
		if !confinedPath(f.Path) || f.Path == "measurements.json" || f.Path == "manifest.json" || f.Path == sealFile || f.Path == signature ||
			f.Bytes == nil || *f.Bytes < 0 || !digestPattern.MatchString(f.SHA256) {
			return nil, errors.New("invalid or unconfined manifest entry")
		}
		if _, duplicate := refs[f.Path]; duplicate {
			return nil, errors.New("duplicate manifest path")
		}
		refs[f.Path] = Ref{f.Path, *f.Bytes, f.SHA256}
	}
	return refs, nil
}

func copyArtifact(source *os.Root, destination string, ref Ref) error {
	input, err := regular(source, ref.Path)
	if err != nil {
		return err
	}
	defer input.Close()
	target := filepath.Join(destination, ref.Path)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	sum, n, err := hashReader(io.TeeReader(input, f))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if sum != ref.SHA256 || n != ref.Bytes {
		return errors.New("manifest artifact digest or size mismatch")
	}
	return nil
}

func readChain(root *os.Root, run string) (Ledger, error) {
	f, err := regular(root, Chain)
	if err != nil {
		return Ledger{}, err
	}
	defer f.Close()
	return ReadChain(f, run)
}

func bindRefs(ledger Ledger, files map[string]Ref) bool {
	if _, ok := files[Chain]; !ok {
		return false
	}
	for path, ref := range ledger.Refs {
		if files[path] != ref {
			return false
		}
	}
	for path, ref := range files {
		if strings.HasPrefix(path, Directory+"/bodies/") || strings.HasPrefix(path, Directory+"/snapshots/") {
			if ledger.Refs[path] != ref && ledger.Summary.Coverage.Traffic {
				return false
			}
		}
	}
	return true
}

func sandboxOf(measurements map[string]any) string {
	env, _ := measurements["environment"].(map[string]any)
	label, _ := env["label"].(string)
	return label
}

func compareServed(measurements map[string]any, ledger Ledger) bool {
	want, err := canonical(ledger.Served)
	got, gotErr := canonical(measurements["served_by"])
	return err == nil && gotErr == nil && bytes.Equal(got, want)
}

// Publish freezes the measurement, manifest and exact listed files. A revision
// is published in one rename after both signing and local verification succeed.
// Authentic incompleteness can be signed and independently diagnosed.
func Publish(verifier, dir, run string, measurements map[string]any) error {
	dest, err := revisionPath(verifier, run)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return errors.New("run already has a published record revision")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	source, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer source.Close()
	rawManifest, err := readFile(source, "manifest.json", maxJSON)
	if err != nil {
		return err
	}
	files, err := parseManifest(rawManifest, run)
	if err != nil {
		return err
	}
	rawMeasurements, err := readFile(source, "measurements.json", maxJSON)
	if err != nil {
		return err
	}
	ledger, err := readChain(source, run)
	if err != nil {
		return err
	}
	if !bindRefs(ledger, files) || !compareServed(measurements, ledger) {
		return errors.New("chain disagrees with manifest or served_by")
	}
	s, err := loadSigner(verifier)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".seal-")
	if err != nil {
		return err
	}
	for _, ref := range files {
		if err := copyArtifact(source, stage, ref); err != nil {
			return fmt.Errorf("freeze %q: %w", ref.Path, err)
		}
	}
	if err := writeStage(stage, "manifest.json", rawManifest); err != nil {
		return err
	}
	if err := writeStage(stage, "measurements.json", rawMeasurements); err != nil {
		return err
	}
	seal := Seal{Version: "record/1", Run: run, Measurements: digest(rawMeasurements), Manifest: digest(rawManifest),
		ChainHead: ledger.Head, Entries: ledger.Entries, Coverage: ledger.Summary.Coverage,
		KeyFingerprint: s.fingerprint, Sandbox: sandboxOf(measurements)}
	raw, err := canonical(seal)
	if err != nil {
		return err
	}
	if err := writeStage(stage, sealFile, raw); err != nil {
		return err
	}
	if err := s.sign(stage); err != nil {
		return err
	}
	if err := s.verify(stage); err != nil {
		return errors.New("new record signature failed local verification")
	}
	if err := freeze(stage); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	return syncDir(filepath.Dir(dest))
}

func writeStage(dir, path string, data []byte) error {
	f, err := os.OpenFile(filepath.Join(dir, path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

func freeze(dir string) error {
	var dirs []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		return errors.Join(f.Chmod(0o400), f.Sync(), f.Close())
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0o500); err != nil {
			return err
		}
		if err := syncDir(dirs[i]); err != nil {
			return err
		}
	}
	return nil
}

func Verify(verifier, run string) Verification {
	v := Verification{Run: run, Reasons: []string{}}
	add := func(reason string) Verification { v.Reasons = append(v.Reasons, reason); return v }
	path, err := revisionPath(verifier, run)
	if err != nil {
		return add("invalid_run")
	}
	verifierRoot, err := os.OpenRoot(verifier)
	if err != nil {
		return add("missing_record")
	}
	defer verifierRoot.Close()
	rel, err := filepath.Rel(verifier, path)
	if err != nil {
		return add("missing_record")
	}
	for prefix := rel; prefix != "."; prefix = filepath.Dir(prefix) {
		info, err := verifierRoot.Lstat(prefix)
		if err != nil {
			return add("missing_record")
		}
		if !info.IsDir() {
			return add("unconfined_revision")
		}
	}
	root, err := verifierRoot.OpenRoot(rel)
	if err != nil {
		return add("missing_record")
	}
	defer root.Close()
	raw, err := readFile(root, sealFile, 1<<20)
	if err != nil {
		return add("missing_seal")
	}
	v.SealSHA256 = "sha256:" + digest(raw)
	v.Revision = v.SealSHA256
	var seal Seal
	canon, canonicalErr := jcs.CanonicalizeJSON(raw)
	if decode(raw, &seal) != nil || canonicalErr != nil || !bytes.Equal(canon, raw) || seal.Version != "record/1" {
		return add("unsupported_seal_format")
	}
	s, err := loadSigner(verifier)
	if err != nil {
		return add("trusted_key_or_cosign_unavailable")
	}
	if s.fingerprint != seal.KeyFingerprint {
		return add("untrusted_key_fingerprint")
	}
	if _, err := readFile(root, signature, 1<<20); err != nil {
		return add("missing_signature")
	}
	if err := s.verify(path); err != nil {
		return add("bad_signature")
	}
	v.Sandbox = seal.Sandbox
	if seal.Run != run {
		add("wrong_run")
	}
	v.verifyContent(root, path, seal)
	sort.Strings(v.Reasons)
	return v
}

func (v *Verification) verifyContent(root *os.Root, path string, seal Seal) {
	add := func(reason string) { v.Reasons = append(v.Reasons, reason) }
	measurements, err := readFile(root, "measurements.json", maxJSON)
	measureOK := err == nil && digest(measurements) == seal.Measurements
	if !measureOK {
		add("measurements_hash_mismatch")
	}
	manifestRaw, err := readFile(root, "manifest.json", maxJSON)
	manifestOK := err == nil && digest(manifestRaw) == seal.Manifest
	if !manifestOK {
		add("manifest_hash_mismatch")
	}
	var files map[string]Ref
	if manifestOK {
		files, err = parseManifest(manifestRaw, v.Run)
		if err != nil {
			add("invalid_manifest: " + err.Error())
			manifestOK = false
		}
	}
	if manifestOK {
		for _, ref := range files {
			f, err := regular(root, ref.Path)
			if err != nil {
				add("manifest_artifact_unavailable: " + ref.Path)
				manifestOK = false
				continue
			}
			h, n, err := hashReader(f)
			f.Close()
			if err != nil || h != ref.SHA256 || n != ref.Bytes {
				add("manifest_artifact_mismatch: " + ref.Path)
				manifestOK = false
			}
		}
	}
	ledger, chainErr := readChain(root, v.Run)
	switch {
	case chainErr != nil:
		add("chain_invalid: " + chainErr.Error())
	case ledger.Head != seal.ChainHead || ledger.Entries != seal.Entries:
		add("signed_chain_head_or_count_mismatch")
	case !reflect.DeepEqual(ledger.Summary.Coverage, seal.Coverage):
		add("signed_chain_coverage_mismatch")
	default:
		if files != nil && !bindRefs(ledger, files) {
			add("chain_manifest_reference_mismatch")
		}
		if !seal.Coverage.Traffic || !seal.Coverage.Attribution {
			for _, reason := range seal.Coverage.Reasons {
				add("authentic_incomplete_capture: " + reason)
			}
		}
	}
	if measureOK {
		data, err := jcs.Normalize(json.RawMessage(measurements))
		rec, _ := data.(map[string]any)
		run, _ := rec["run"].(map[string]any)
		if err != nil || run["id"] != v.Run || sandboxOf(rec) != seal.Sandbox || seal.Sandbox == "" {
			add("measurement_run_or_sandbox_mismatch")
		}
		if chainErr == nil && !compareServed(rec, ledger) {
			add("served_by_mismatch")
		}
	}
	if measureOK && manifestOK {
		for _, check := range validate.Dir(path) {
			if !check.OK {
				// Existing validation errors may embed user-controlled values.
				add("rfc0002_validation_failed: " + check.Name)
			}
		}
	}
}

// HasRevision distinguishes an interrupted seal from a completed publication.
func HasRevision(verifier, run string) (bool, error) {
	path, err := revisionPath(verifier, run)
	if err != nil {
		return false, err
	}
	_, err = os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
