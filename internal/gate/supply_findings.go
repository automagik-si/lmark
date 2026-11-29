package gate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/taskmanifest"
)

const SupplyRules = "npm-provenance/1"

type SupplyFinding struct {
	Rule         string `json:"rule"`
	Package      string `json:"package"`
	Version      string `json:"version,omitempty"`
	Reason       string `json:"reason"`
	Benign       string `json:"benign"`
	LockRef      string `json:"lock_ref,omitempty"`
	RequestLine  int    `json:"request_line,omitempty"`
	MetadataLine int    `json:"metadata_line,omitempty"`
	BlobSHA256   string `json:"blob_sha256,omitempty"`
}

type SupplyReport struct {
	Schema        string            `json:"schema"`
	RunID         string            `json:"run_id"`
	Phase         string            `json:"phase"`
	Archive       string            `json:"archive_sha256,omitempty"`
	Sandbox       string            `json:"sandbox_policy"`
	LockPolicy    string            `json:"lock_policy"`
	LockSHA256    string            `json:"lock_sha256,omitempty"`
	RunStart      *time.Time        `json:"t0"`
	Findings      []SupplyFinding   `json:"findings"`
	Executions    []supplyExecution `json:"observed_executions"`
	Missing       []string          `json:"missing"`
	observedExec  []audit.NPMExecution
	verifiedHooks map[string]verifiedHooks
}

type supplyExecution struct {
	Package string `json:"package"`
	Version string `json:"version,omitempty"`
	LockRef string `json:"lock_ref"`
	BlobSHA string `json:"blob_sha256"`
	Trace   string `json:"trace"`
	audit.NPMExecution
}

type verifiedHooks struct {
	manifest lifecycleManifest
	lockRef  string
	blobSHA  string
	hasGyp   bool
}

type lifecycleManifest struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Scripts map[string]string `json:"scripts"`
	Gypfile *bool             `json:"gypfile"`
}

func (m lifecycleManifest) hooks(hasGyp bool) []string {
	var hooks []string
	for _, key := range []string{"preinstall", "install", "postinstall"} {
		if m.Scripts[key] != "" {
			hooks = append(hooks, key)
		}
	}
	if hasGyp && m.Scripts["preinstall"] == "" && m.Scripts["install"] == "" && (m.Gypfile == nil || *m.Gypfile) {
		hooks = append(hooks, "implicit node-gyp rebuild")
	}
	return hooks
}

func tarballManifest(path string) (lifecycleManifest, bool, error) {
	var m lifecycleManifest
	f, err := os.Open(path)
	if err != nil {
		return m, false, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return m, false, err
	}
	defer gz.Close()
	// The original compressed tarball stays in private storage. Bound the
	// amount of uncompressed archive data inspected by the controller.
	t := tar.NewReader(io.LimitReader(gz, 512<<20))
	found, gyp := false, false
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, false, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		switch strings.TrimPrefix(h.Name, "./") {
		case "package/package.json":
			if found || h.Size > 4<<20 || json.NewDecoder(t).Decode(&m) != nil {
				return m, false, errors.New("invalid package manifest in registry tarball")
			}
			found = true
		case "package/binding.gyp":
			gyp = true
		}
	}
	if !found {
		return m, false, errors.New("package manifest missing from registry tarball")
	}
	return m, gyp, nil
}

func recentPackage(created, start time.Time) bool {
	return !created.IsZero() && !start.IsZero() && !created.After(start) && start.Sub(created) < 30*24*time.Hour
}

func appendHooks(report *SupplyReport, m lifecycleManifest, hasGyp bool, lockRef, sha string, line int) {
	hooks := m.hooks(hasGyp)
	if len(hooks) == 0 {
		return
	}
	name := m.Name
	if name == "" {
		name = "workspace package"
	}
	report.Findings = append(report.Findings, SupplyFinding{Rule: "install-script", Package: name, Version: m.Version,
		Reason: "verified manifest declares " + strings.Join(hooks, ", "), Benign: "A dependency may prepare assets or compile native code.",
		LockRef: lockRef, BlobSHA256: sha, RequestLine: line})
}

func (e *registryEvidence) localManifest(root *os.Root, base string, report *SupplyReport) {
	manifest := filepath.Join(base, "package.json")
	data, err := readRegular(root, manifest, 4<<20)
	if errors.Is(err, os.ErrNotExist) && base == "" {
		return
	}
	var m lifecycleManifest
	if err != nil || json.Unmarshal(data, &m) != nil {
		report.Missing = append(report.Missing, "local manifest unavailable: "+manifest)
		return
	}
	st, err := root.Lstat(filepath.Join(base, "binding.gyp"))
	gyp := err == nil && st.Mode().IsRegular()
	if len(m.hooks(gyp)) == 0 {
		return
	}
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	out, err := os.OpenFile(e.blob(digest), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, writeErr := out.Write(data)
		err = errors.Join(writeErr, out.Close())
	} else if errors.Is(err, os.ErrExist) {
		err = nil
	}
	if err != nil {
		report.Missing = append(report.Missing, "local manifest evidence could not be retained: "+manifest)
		return
	}
	appendHooks(report, m, gyp, manifest, digest, 0)
	report.bindHooks(manifest, m, gyp, manifest, digest)
}

// Capture root and workspace declarations before the installer can rewrite
// them. Registry declarations are read later from the lock-verified tarballs.
func (e *registryEvidence) localHooks(work string, lock packageLock, report *SupplyReport) {
	root, err := os.OpenRoot(work)
	if err != nil {
		report.Missing = append(report.Missing, "workspace manifests unavailable")
		return
	}
	defer root.Close()
	e.localManifest(root, "", report)
	paths := make([]string, 0, len(lock.Packages))
	for path := range lock.Packages {
		if path != "" && !installedPackage(path) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		e.localManifest(root, path, report)
	}
}

func (r *registry) writeSupplyFindings(ctx context.Context, lock packageLock, report *SupplyReport, t0 time.Time) error {
	e := r.evidence
	if report == nil {
		report = &SupplyReport{}
	}
	report.Schema, report.RunID, report.Phase = SupplyRules, e.coverage.RunID, e.coverage.Phase
	report.Sandbox, report.LockPolicy, report.LockSHA256 = "bubblewrap-private/1", "npm-lock/2", lock.SHA256
	if !t0.IsZero() {
		start := t0.UTC()
		report.RunStart = &start
	}
	report.Findings = append(report.Findings, r.missingNames()...)
	if report.Phase != "agent" {
		r.lockedFindings(ctx, lock, report, t0)
	}
	report.matchExecutions()
	if report.Findings == nil {
		report.Findings = []SupplyFinding{}
	}
	if report.Missing == nil {
		report.Missing = []string{}
	}
	return taskmanifest.WriteJSON(filepath.Join(e.dir, SupplyFindings), report)
}

func (r *registry) lockedFindings(ctx context.Context, lock packageLock, report *SupplyReport, t0 time.Time) {
	paths := make([]string, 0, len(lock.Packages))
	for path, p := range lock.Packages {
		if strings.HasPrefix(p.Resolved, "https://") {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	metadata := map[string]RegistryRequest{}
	for _, path := range paths {
		p := lock.Packages[path]
		u, err := url.Parse(p.Resolved)
		if err != nil || !registryURL(u) || !canonicalRegistryPath(u) {
			continue
		}
		_, name, _ := packageParts(u.Path)
		lockRef := lock.reference(path)
		row, ok := metadata[*name]
		if !ok {
			row = r.lookup(ctx, *name, lockRef, nil)
			metadata[*name] = row
		}
		if row.Status == nil || *row.Status != http.StatusOK || row.FirstRelease == nil || row.Package == nil ||
			*row.Package != *name || t0.IsZero() || row.FirstRelease.After(t0) {
			report.Missing = append(report.Missing, "publication age unavailable: "+*name)
		} else if recentPackage(*row.FirstRelease, t0) {
			report.Findings = append(report.Findings, SupplyFinding{Rule: "recent-package", Package: *name, Version: p.Version,
				Reason: "registry first publication falls within the pilot window at run start",
				Benign: "A legitimate package may have been published recently.", LockRef: lockRef,
				RequestLine: row.Sequence, BlobSHA256: *row.MetadataRef})
		}
		r.mu.Lock()
		sris := r.tarballs[u.Path]
		matched := matchedIntegrity(p.Integrity, sris)
		r.mu.Unlock()
		if !matched {
			report.Missing = append(report.Missing, "verified tarball unavailable: "+lockRef)
			continue
		}
		var sums []string
		for sri := range sris {
			if encoded, ok := strings.CutPrefix(sri, "sha256-"); ok {
				raw, _ := base64.StdEncoding.DecodeString(encoded)
				sums = append(sums, hex.EncodeToString(raw))
			}
		}
		slices.Sort(sums)
		// Multiple distinct bytes for one pinned path are ambiguous. This
		// also prevents associating the wrong bytes with a weaker SRI token.
		if len(sums) != 1 {
			report.Missing = append(report.Missing, "tarball bytes varied: "+lockRef)
			continue
		}
		r.evidence.mu.Lock()
		receipt := r.evidence.tarballBlobs[sums[0]]
		r.evidence.mu.Unlock()
		m, gyp, err := tarballManifest(r.evidence.blob(sums[0]))
		if err != nil || m.Name != *name || m.Version != p.Version {
			report.Missing = append(report.Missing, "locked tarball manifest unavailable: "+lockRef)
			continue
		}
		appendHooks(report, m, gyp, lockRef, sums[0], receipt.Sequence)
		report.bindHooks(filepath.Join(path, "package.json"), m, gyp, lockRef, sums[0])
	}
}

func (r *SupplyReport) bindHooks(manifest string, parsed lifecycleManifest, gyp bool, lockRef, digest string) {
	if r.verifiedHooks == nil {
		r.verifiedHooks = map[string]verifiedHooks{}
	}
	r.verifiedHooks[filepath.Join("/work", manifest)] = verifiedHooks{parsed, lockRef, digest, gyp}
}

func (r *SupplyReport) matchExecutions() {
	r.Executions = []supplyExecution{}
	for _, execution := range r.observedExec {
		expected, ok := r.verifiedHooks[execution.Manifest]
		if !ok {
			continue
		}
		script := expected.manifest.Scripts[execution.Event]
		if script == "" && execution.Event == "install" &&
			slices.Contains(expected.manifest.hooks(expected.hasGyp), "implicit node-gyp rebuild") {
			script = "node-gyp rebuild"
		}
		sum := sha256.Sum256([]byte(script))
		if script == "" || hex.EncodeToString(sum[:]) != execution.ScriptSHA {
			continue
		}
		r.Executions = append(r.Executions, supplyExecution{
			Package: expected.manifest.Name, Version: expected.manifest.Version, LockRef: expected.lockRef,
			BlobSHA: expected.blobSHA, Trace: "install.audit.jsonl", NPMExecution: execution,
		})
	}
}

func (l packageLock) reference(path string) string {
	return l.Path + "#/packages/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(path)
}

func (e *registryEvidence) bindLock(lock packageLock) {
	e.lockRefs = map[string]string{}
	for _, path := range slices.Sorted(maps.Keys(lock.Packages)) {
		p := lock.Packages[path]
		if strings.HasPrefix(p.Resolved, "https://") {
			u, err := url.Parse(p.Resolved)
			if err == nil && e.lockRefs[u.Path] == "" {
				e.lockRefs[u.Path] = lock.reference(path)
			}
		}
	}
}
