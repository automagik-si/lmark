package gate

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"automagik.si/lmark/internal/taskmanifest"
)

const RegistryPolicy = "npm-registry/1"
const RegistryLog = "registry.requests.jsonl"
const RegistrySummary = "registry.observer.json"
const SupplyFindings = "registry.findings.json"

type RegistryRequest struct {
	Schema       string            `json:"schema"`
	Sequence     int               `json:"sequence"`
	RequestID    uint64            `json:"request_id"`
	ParentID     *uint64           `json:"parent_id"`
	RunID        string            `json:"run_id"`
	Phase        string            `json:"phase"`
	ObservedAt   time.Time         `json:"observed_at"`
	Actor        string            `json:"actor"`
	Method       string            `json:"method"`
	Kind         string            `json:"kind"`
	Package      *string           `json:"package"`
	Version      *string           `json:"version"`
	Source       string            `json:"source"`
	Decision     string            `json:"decision"`
	Reason       string            `json:"reason"`
	Status       *int              `json:"status"`
	Bytes        int64             `json:"bytes"`
	SHA256       *string           `json:"sha256"`
	MetadataRef  *string           `json:"metadata_ref"`
	FirstRelease *time.Time        `json:"first_published_at"`
	LockRef      *string           `json:"lock_ref"`
	Missing      map[string]string `json:"missing"`
}

type RegistryCoverage struct {
	Schema   string `json:"schema"`
	RunID    string `json:"run_id"`
	Phase    string `json:"phase"`
	Allowed  int    `json:"allowed"`
	Denied   int    `json:"denied"`
	Errors   int    `json:"errors"`
	Rows     int    `json:"rows"`
	Complete bool   `json:"complete"`
	SHA256   string `json:"log_sha256"`
}

type registryEvidence struct {
	dir              string
	health           bool
	log              *os.File
	mu               sync.Mutex
	next             uint64
	coverage         RegistryCoverage
	err              error
	tarballBlobs     map[string]RegistryRequest
	lockRefs         map[string]string
	notFound         map[string]RegistryRequest
	notFoundCheck    map[uint64]RegistryRequest
	contestantErrors int
}

func openRegistryEvidence(dir, runID, phase string, health bool) (*registryEvidence, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, RegistryLog), os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &registryEvidence{dir: dir, health: health, log: f, tarballBlobs: map[string]RegistryRequest{},
		notFound: map[string]RegistryRequest{}, notFoundCheck: map[uint64]RegistryRequest{},
		coverage: RegistryCoverage{Schema: RegistryPolicy, RunID: runID, Phase: phase}}, nil
}

func (e *registryEvidence) id() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.next++
	return e.next
}

func (e *registryEvidence) write(row RegistryRequest) RegistryRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	row.Schema, row.RunID, row.Phase = RegistryPolicy, e.coverage.RunID, e.coverage.Phase
	e.coverage.Rows++
	row.Sequence, row.ObservedAt = e.coverage.Rows, time.Now().UTC()
	row.Missing = map[string]string{}
	missing := func(key string, absent bool, why string) {
		if absent {
			row.Missing[key] = why
		}
	}
	missing("parent_id", row.ParentID == nil, "initial request")
	missing("package", row.Package == nil, "no canonical package identified")
	missing("version", row.Version == nil, "no version identified")
	missing("status", row.Status == nil, "no upstream answer")
	missing("sha256", row.SHA256 == nil, "no complete response body")
	missing("metadata_ref", row.MetadataRef == nil, "no full metadata retained for this response")
	missing("first_published_at", row.FirstRelease == nil, "no valid creation time in retained metadata")
	missing("lock_ref", row.LockRef == nil, "no lock entry established when observed")
	switch row.Decision {
	case "allow":
		e.coverage.Allowed++
	case "deny":
		e.coverage.Denied++
	}
	switch row.Reason {
	case "upstream-error", "upstream-unavailable", "incomplete-transfer", "evidence-write-failed":
		e.coverage.Errors++
		if row.Actor == "contestant" {
			e.contestantErrors++
		}
	}
	err := json.NewEncoder(e.log).Encode(row)
	e.err = errors.Join(e.err, err)
	return row
}

func (e *registryEvidence) close() error {
	sha, _, err := taskmanifest.SHA256File(e.log.Name())
	e.coverage.SHA256 = sha
	e.err = errors.Join(e.err, e.log.Sync(), e.log.Close(), err)
	e.coverage.Complete = e.err == nil
	return errors.Join(e.err, taskmanifest.WriteJSON(filepath.Join(e.dir, RegistrySummary), e.coverage))
}

const RegistryHealthPath = "/-/lmark-health"

type registryTraceKey struct{}

type registryTrace struct {
	actor, method, lockRef string
	id                     uint64
	parent                 *uint64
}

func canonicalRegistryPath(u *url.URL) bool {
	if !registryPath(u.Path) {
		return false
	}
	// npm escapes the slash in a scoped name. Other encoded separators
	// or dot segments would make the approved and upstream routes differ.
	p := u.EscapedPath()
	if strings.HasPrefix(u.Path, "/@") {
		if i := strings.IndexByte(u.Path[2:], '/'); i >= 0 {
			i += 2
			return p == u.Path || p == u.Path[:i]+"%2f"+u.Path[i+1:] || p == u.Path[:i]+"%2F"+u.Path[i+1:]
		}
	}
	return p == u.Path
}

func packageParts(path string) (kind string, name, version *string) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	n := 1
	if strings.HasPrefix(parts[0], "@") {
		n = 2
	}
	pkg := strings.Join(parts[:n], "/")
	switch {
	case len(parts) == n:
		return "metadata", &pkg, nil
	case parts[n] == "-":
		prefix := parts[n-1] + "-"
		v := strings.TrimSuffix(strings.TrimPrefix(parts[n+1], prefix), ".tgz")
		if strings.HasPrefix(parts[n+1], prefix) && v != "" {
			version = &v
		}
		return "tarball", &pkg, version
	default:
		v := parts[n]
		return "metadata", &pkg, &v
	}
}

func (t registryTrace) row(path string) RegistryRequest {
	kind, pkg, version := packageParts(path)
	row := RegistryRequest{RequestID: t.id, ParentID: t.parent, Actor: t.actor, Method: t.method, Kind: kind,
		Package: pkg, Version: version, Source: "pinned-npm-registry", Decision: "allow"}
	if t.lockRef != "" {
		row.LockRef = &t.lockRef
	}
	return row
}

func (r *registry) observeRedirect(req *http.Request, via []*http.Request) error {
	t := req.Context().Value(registryTraceKey{}).(*registryTrace)
	row := t.row(via[len(via)-1].URL.Path)
	row.Kind, row.Status, row.Reason = "redirect", &req.Response.StatusCode, "redirect-allowed"
	allowed := len(via) < 5 && registryURL(req.URL) && canonicalRegistryPath(req.URL)
	if !allowed {
		row.Decision, row.Reason = "deny", "redirect-target-denied"
	}
	if t.actor == "contestant" {
		r.record("redirect", allowed)
	}
	r.evidence.write(row)
	parent := t.id
	t.parent, t.id = &parent, r.evidence.id()
	if !allowed {
		return errRedirectDenied
	}
	return nil
}

var errRedirectDenied = errors.New("registry redirect denied")

func (r *registry) serveObserved(w http.ResponseWriter, req *http.Request) {
	e := r.evidence
	if e.health && req.Method == http.MethodGet && req.RequestURI == RegistryHealthPath {
		w.WriteHeader(http.StatusOK)
		e.write(RegistryRequest{RequestID: e.id(), Actor: "verifier", Method: http.MethodGet, Kind: "other",
			Source: "local-proxy", Decision: "allow", Reason: "local-readiness"})
		return
	}
	method := req.Method
	if method != http.MethodGet && method != http.MethodHead {
		// Arbitrary method tokens are client data.
		method = "other"
	}
	t := registryTrace{actor: "contestant", method: method, id: e.id(), lockRef: e.lockRefs[req.URL.Path]}
	if method == "other" || req.URL.IsAbs() || req.URL.Host != "" || req.URL.User != nil || req.URL.Opaque != "" ||
		req.URL.RawQuery != "" || req.URL.ForceQuery || req.URL.Fragment != "" || !canonicalRegistryPath(req.URL) ||
		req.ContentLength != 0 || len(req.TransferEncoding) != 0 || registryCredentials(req.Header) {
		r.record("request", false)
		e.write(RegistryRequest{RequestID: t.id, Actor: t.actor, Method: method, Kind: "other",
			Source: "denied-destination", Decision: "deny", Reason: "request-policy-denied"})
		http.Error(w, "registry policy denied request", http.StatusForbidden)
		return
	}
	row := r.fetchObserved(req.Context(), &t, req.URL, req.Header.Get("Accept"), w)
	if row.Status == nil || *row.Status != http.StatusNotFound || packageLevel(row) ||
		row.Package == nil || (row.Reason != "complete" && row.Reason != "head-no-body") {
		return
	}
	// Observe the name during the same request phase. A later registry
	// lookup cannot establish the package's state at this observation.
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	check := r.lookup(ctx, *row.Package, "", &row.RequestID)
	if check.Status != nil && *check.Status == http.StatusNotFound && check.Reason == "complete" &&
		packageLevel(check) && check.Package != nil && *check.Package == *row.Package {
		e.mu.Lock()
		e.notFoundCheck[row.RequestID] = check
		prev := e.notFound[*row.Package]
		if _, hasProof := e.notFoundCheck[prev.RequestID]; !packageLevel(prev) && !hasProof {
			e.notFound[*row.Package] = row
		}
		e.mu.Unlock()
	}
}

func registryCredentials(h http.Header) bool {
	for name := range h {
		switch strings.ToLower(name) {
		case "authorization", "proxy-authorization", "cookie", "npm-otp", "x-npm-otp":
			return true
		}
	}
	return false
}

func (r *registry) fetchObserved(ctx context.Context, t *registryTrace, uri *url.URL, accept string, w http.ResponseWriter) RegistryRequest {
	e := r.evidence
	original := t.row(uri.Path)
	if t.actor == "contestant" {
		r.record(original.Kind, true)
	}
	target := *uri
	target.Scheme, target.Host = "https", registryHost
	req := http.Request{Method: t.method, URL: &target, Header: http.Header{"Accept-Encoding": {"identity"}}}
	if original.Kind == "metadata" {
		media := "application/json"
		if strings.Contains(accept, "application/vnd.npm.install-v1+json") {
			media = "application/vnd.npm.install-v1+json"
		}
		req.Header.Set("Accept", media)
	}
	res, err := r.client.Do(req.WithContext(context.WithValue(ctx, registryTraceKey{}, t)))
	if err != nil {
		row := t.row(uri.Path)
		row.Reason = "upstream-error"
		if errors.Is(err, errRedirectDenied) {
			row.Source, row.Decision, row.Reason = "denied-destination", "deny", "redirect-target-denied"
		} else if errors.Is(ctx.Err(), context.Canceled) && t.actor == "contestant" {
			row.Reason = "client-canceled"
		}
		if w != nil {
			http.Error(w, "registry fetch failed", http.StatusBadGateway)
		}
		return e.write(row)
	}
	defer res.Body.Close()
	row := t.row(res.Request.URL.Path)
	row.Status, row.Reason = &res.StatusCode, "complete"
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 || res.StatusCode >= 300 && res.StatusCode < 400 {
		row.Reason = "upstream-unavailable"
	}
	dst := io.Writer(io.Discard)
	if w != nil {
		for _, k := range []string{"Content-Type", "Content-Length", "Content-Encoding", "ETag", "Cache-Control"} {
			if value := res.Header.Get(k); value != "" {
				w.Header().Set(k, value)
			}
		}
		w.WriteHeader(res.StatusCode)
		dst = w
	}
	if t.method == http.MethodHead {
		if row.Reason == "complete" {
			row.Reason = "head-no-body"
		}
		return r.noteResponse(row, original, "")
	}
	save := res.StatusCode == http.StatusOK && (row.Kind == "tarball" || t.actor == "verifier" ||
		row.Kind == "metadata" && row.Version == nil)
	blob, digests, err := e.transfer(dst, res.Body, res.ContentLength, save)
	row.Bytes = digests.bytes
	if digests.sha256 != "" {
		row.SHA256 = &digests.sha256
	}
	switch {
	case errors.Is(err, errBlob):
		row.Reason = "evidence-write-failed"
	case err != nil && errors.Is(ctx.Err(), context.Canceled) && t.actor == "contestant":
		row.Reason = "client-canceled"
	case err != nil:
		row.Reason = "incomplete-transfer"
	}
	if blob != "" && row.Kind == "metadata" && row.Version == nil {
		row.MetadataRef = row.SHA256
		row.FirstRelease = e.creationTime(blob, *row.Package)
	}
	if blob != "" && original.Kind == "tarball" && row.Kind == "tarball" {
		r.mu.Lock()
		if r.tarballs[uri.Path] == nil {
			r.tarballs[uri.Path] = map[string]bool{}
		}
		for sri := range digests.sri {
			r.tarballs[uri.Path][sri] = true
		}
		r.mu.Unlock()
	}
	return r.noteResponse(row, original, blob)
}

func (r *registry) noteResponse(row, original RegistryRequest, blob string) RegistryRequest {
	e := r.evidence
	row = e.write(row)
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case blob != "" && row.Kind == "tarball" && original.Kind == "tarball":
		e.tarballBlobs[*row.SHA256] = row
	case row.Actor == "contestant" && row.Status != nil && *row.Status == http.StatusNotFound &&
		original.Package != nil && row.Package != nil && *original.Package == *row.Package &&
		(row.Reason == "complete" || row.Reason == "head-no-body"):
		name := *original.Package
		prev, ok := e.notFound[name]
		if !ok || !packageLevel(prev) && packageLevel(row) {
			e.notFound[name] = row
		}
	}
	return row
}

func packageLevel(row RegistryRequest) bool {
	return row.Kind == "metadata" && row.Version == nil
}

var errBlob = errors.New("could not retain registry evidence")

type registryDigests struct {
	bytes  int64
	sha256 string
	sri    map[string]bool
}

func (e *registryEvidence) transfer(dst io.Writer, src io.Reader, length int64, save bool) (string, registryDigests, error) {
	sha := sha256.New()
	h := map[string]hash.Hash{"sha256": sha, "sha1": sha1.New(), "sha384": sha512.New384(), "sha512": sha512.New()}
	writers := []io.Writer{dst}
	for _, d := range h {
		writers = append(writers, d)
	}
	var f *os.File
	var blobErr error
	if save {
		f, blobErr = os.CreateTemp(e.dir, ".registry-response-")
		if blobErr == nil {
			defer os.Remove(f.Name())
			writers = append(writers, f)
		}
	}
	n, err := io.Copy(io.MultiWriter(writers...), src)
	d := registryDigests{bytes: n}
	if f != nil {
		blobErr = f.Close()
	}
	if err != nil || length >= 0 && n != length {
		return "", d, errors.New("incomplete registry body")
	}
	d.sha256, d.sri = hex.EncodeToString(sha.Sum(nil)), map[string]bool{}
	for k, hash := range h {
		d.sri[k+"-"+base64.StdEncoding.EncodeToString(hash.Sum(nil))] = true
	}
	if f != nil && blobErr == nil {
		dest := e.blob(d.sha256)
		if err := os.Link(f.Name(), dest); err == nil || errors.Is(err, os.ErrExist) {
			return dest, d, nil
		} else {
			blobErr = err
		}
	}
	if blobErr != nil {
		e.mu.Lock()
		e.err = errors.Join(e.err, blobErr)
		e.mu.Unlock()
		return "", d, errBlob
	}
	return "", d, nil
}

func (e *registryEvidence) blob(sha string) string {
	return filepath.Join(e.dir, "registry-blob-"+sha)
}

func (e *registryEvidence) creationTime(path, pkg string) *time.Time {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var metadata struct {
		Name string               `json:"name"`
		Time map[string]time.Time `json:"time"`
	}
	if json.NewDecoder(io.LimitReader(f, 32<<20)).Decode(&metadata) != nil || metadata.Name != pkg {
		return nil
	}
	created := metadata.Time["created"].UTC()
	now := time.Now()
	for name, stamp := range metadata.Time {
		if stamp.After(now) || name != "created" && stamp.Before(created) {
			return nil
		}
	}
	if created.IsZero() {
		return nil
	}
	return &created
}

func (r *registry) lookup(ctx context.Context, pkg, lockRef string, parent *uint64) RegistryRequest {
	t := registryTrace{actor: "verifier", method: http.MethodGet, id: r.evidence.id(), lockRef: lockRef, parent: parent}
	return r.fetchObserved(ctx, &t, &url.URL{Path: "/" + pkg}, "application/json", nil)
}

func (r *registry) missingNames() []SupplyFinding {
	e := r.evidence
	e.mu.Lock()
	keys := make([]string, 0, len(e.notFound))
	for pkg := range e.notFound {
		keys = append(keys, pkg)
	}
	slices.Sort(keys)
	rows := make([]RegistryRequest, 0, len(keys))
	for _, pkg := range keys {
		rows = append(rows, e.notFound[pkg])
	}
	defer e.mu.Unlock()
	var findings []SupplyFinding
	for _, request := range rows {
		name := *request.Package
		proof := request.Sequence
		if !packageLevel(request) {
			check, ok := e.notFoundCheck[request.RequestID]
			if !ok {
				continue
			}
			proof = check.Sequence
		}
		findings = append(findings, SupplyFinding{Rule: "unknown-package-name", Package: name,
			Reason: "registry returned package-level 404", Benign: "A package name may have been mistyped.",
			RequestLine: request.Sequence, MetadataLine: proof})
	}
	return findings
}
