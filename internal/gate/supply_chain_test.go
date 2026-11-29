package gate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/sandbox"
)

const fixtureRun = "01-viewer/null/1"
const demoManifest = `{"name":"demo","version":"1.0.0","scripts":{"postinstall":"node -e 'require(\"node:fs\").writeFileSync(\"hook-ran\", \"in-jail\")'"}}`
const demoTarball = "/demo/-/demo-1.0.0.tgz"

func fixtureTarball(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	archive := tar.NewWriter(gz)
	if err := archive.WriteHeader(&tar.Header{Name: "package/package.json", Mode: 0o644, Size: int64(len(demoManifest))}); err != nil {
		t.Fatal(err)
	}
	_, err := io.WriteString(archive, demoManifest)
	if err := errors.Join(err, archive.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

// The fixture authenticates its own certificate. The client still starts
// from the production registry URL and runs the production redirect checks.
func fixtureTransport(t *testing.T, body []byte, created time.Time) *http.Transport {
	t.Helper()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/demo":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"name":"demo","time":{"created":%q,"1.0.0":%q}}`, created.Format(time.RFC3339), created.Format(time.RFC3339))
		case demoTarball:
			if body == nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(body)
		case "/redirect":
			http.Redirect(w, r, "https://"+registryHost+"/demo", http.StatusFound)
		case "/redirect-offsite":
			http.Redirect(w, r, "https://forbidden.invalid/demo?private-marker", http.StatusFound)
		case "/outage":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	transport := s.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "127.0.0.1"
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != registryHost+":443" {
			t.Errorf("unexpected upstream route: %s", addr)
			return nil, errors.New("unexpected fixture dial")
		}
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	t.Cleanup(transport.CloseIdleConnections)
	return transport
}

func registryFixture(t *testing.T, dir string, transport http.RoundTripper) (*registry, string) {
	t.Helper()
	evidence, err := openRegistryEvidence(dir, fixtureRun, "gate.install", false)
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(dir, "legacy.log"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serveRegistryWith(l, log, evidence, transport), "http://" + l.Addr().String()
}

func readFixtureJSON[T any](t *testing.T, path string) T {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result T
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestRegistryProvenance(t *testing.T) {
	dir := t.TempDir()
	body := fixtureTarball(t)
	t0 := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	proxy, base := registryFixture(t, dir, fixtureTransport(t, body, t0.Add(-29*24*time.Hour)))
	client := &http.Client{Timeout: 5 * time.Second}
	for _, tc := range []struct {
		method, path, auth string
		status             int
	}{
		{http.MethodGet, "/redirect", "", http.StatusOK},
		{http.MethodHead, "/demo", "", http.StatusOK},
		{http.MethodGet, demoTarball, "", http.StatusOK},
		{http.MethodGet, "/ghost", "", http.StatusNotFound},
		{http.MethodGet, "/ghost-version/1.0.0", "", http.StatusNotFound},
		{http.MethodGet, "/demo/999.0.0", "", http.StatusNotFound},
		{http.MethodGet, "/outage", "", http.StatusServiceUnavailable},
		{http.MethodGet, "/redirect-offsite", "", http.StatusBadGateway},
		{http.MethodGet, "/demo?private-marker", "", http.StatusForbidden},
		{http.MethodGet, "/demo", "private-marker", http.StatusForbidden},
		{http.MethodPost, "/demo", "", http.StatusForbidden},
	} {
		req, err := http.NewRequest(tc.method, base+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status {
			t.Fatalf("%s %s returned %d, %v", tc.method, tc.path, res.StatusCode, err)
		}
	}
	if err := proxy.stopAccepting(); err != nil {
		t.Fatal(err)
	}
	sha := sha512.Sum512(body)
	lock := packageLock{Path: "package-lock.json", Packages: map[string]lockedPackage{"node_modules/demo": {
		Version: "1.0.0", Resolved: "https://" + registryHost + demoTarball, Integrity: "sha512-" + base64.StdEncoding.EncodeToString(sha[:]),
	}}}
	if err := proxy.writeSupplyFindings(context.Background(), lock, nil, t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := proxy.close(); err != nil {
		t.Fatal(err)
	}
	artifact, err := os.ReadFile(filepath.Join(dir, RegistryLog))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(artifact), "private-marker") || strings.Contains(string(artifact), "forbidden.invalid") {
		t.Fatal("credentials or denied destination leaked into registry evidence")
	}
	ids := map[uint64]bool{}
	for i, raw := range bytes.Split(bytes.TrimSpace(artifact), []byte{'\n'}) {
		var row RegistryRequest
		if err := json.Unmarshal(raw, &row); err != nil || row.Sequence != i+1 || ids[row.RequestID] ||
			row.ParentID != nil && !ids[*row.ParentID] {
			t.Fatalf("invalid terminal request record %q: %v", raw, err)
		}
		ids[row.RequestID] = true
	}
	summary := readFixtureJSON[RegistryCoverage](t, filepath.Join(dir, RegistrySummary))
	digest := sha256.Sum256(artifact)
	if !summary.Complete || summary.Errors != 1 || summary.Denied != 5 || summary.Rows != len(ids) ||
		summary.SHA256 != hex.EncodeToString(digest[:]) || summary.Rows != summary.Allowed+summary.Denied {
		t.Fatalf("registry coverage: %+v", summary)
	}
	report := readFixtureJSON[SupplyReport](t, filepath.Join(dir, SupplyFindings))
	var findings []string
	for _, finding := range report.Findings {
		findings = append(findings, finding.Rule+":"+finding.Package)
		if finding.BlobSHA256 != "" {
			blob, err := os.ReadFile(filepath.Join(dir, "registry-blob-"+finding.BlobSHA256))
			digest := sha256.Sum256(blob)
			if err != nil || hex.EncodeToString(digest[:]) != finding.BlobSHA256 {
				t.Fatalf("private blob does not match the finding: %+v, %v", finding, err)
			}
		}
	}
	slices.Sort(findings)
	want := []string{"install-script:demo", "recent-package:demo", "unknown-package-name:ghost", "unknown-package-name:ghost-version"}
	if !slices.Equal(findings, want) {
		t.Fatalf("findings %v, want %v (missing %v)", findings, want, report.Missing)
	}
}

func TestRegistryAgeBoundary(t *testing.T) {
	t0 := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		created time.Time
		want    bool
	}{
		{t0, true},
		{t0.Add(time.Nanosecond), false},
		{t0.Add(-30*24*time.Hour + time.Nanosecond), true},
		{t0.Add(-30 * 24 * time.Hour), false},
		{time.Time{}, false},
	} {
		if recentPackage(tc.created, t0) != tc.want {
			t.Fatalf("publication %v at run start %v, want recent=%t", tc.created, t0, tc.want)
		}
	}
}

func TestSupplyChainLockedInstall(t *testing.T) {
	bin := os.Getenv("LMARK_TEST_W41_BIN")
	if bin == "" {
		t.Skip("set LMARK_TEST_W41_BIN to exercise bubblewrap with the built lmark binary")
	}
	root := t.TempDir()
	start := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	tarball := fixtureTarball(t)
	sum := sha512.Sum512(tarball)
	sri := "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
	output := filepath.Join(root, "evidence")
	if err := os.Mkdir(output, 0o700); err != nil {
		t.Fatal(err)
	}
	tc := jail.DefaultToolchain()
	tc.Lmark, tc.Omp, tc.Playwright = bin, "", nil
	v := verification{Options: Options{RunID: fixtureRun, Output: output, RunStart: start, Audit: true},
		root: root, tc: tc, evidence: map[string]any{}, verdict: Verdict{Checks: map[string]Check{}},
		registryTransport: fixtureTransport(t, tarball, start.Add(-24*time.Hour))}
	j, err := v.newJail("install", false)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rootManifest := `{"name":"root","version":"1.0.0","dependencies":{"demo":"1.0.0"}}`
	lock := fmt.Sprintf(`{"lockfileVersion":3,"packages":{"":%s,"node_modules/demo":{"version":"1.0.0","resolved":"https://%s%s","integrity":%q,"hasInstallScript":true}}}`,
		rootManifest, registryHost, demoTarball, sri)
	mustWrite(filepath.Join(j.Work(), "package.json"), rootManifest)
	mustWrite(filepath.Join(j.Work(), "package-lock.json"), lock)
	mustWrite(filepath.Join(j.Work(), "node_modules/must-not-survive"), "preinstalled dependency")
	mustWrite(filepath.Join(j.Work(), "fixtures/value"), "public")
	hidden := filepath.Join(root, "hidden-fixtures")
	mustWrite(filepath.Join(hidden, "value"), "swapped")
	cfg := app.Config{Install: "npm ci", Build: "test ! -e /gate-registry.sock && test ! -e node_modules/must-not-survive && test \"$(cat node_modules/demo/hook-ran)\" = in-jail && cp fixtures/value built-value"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if !v.install(ctx, j, cfg) {
		log, _ := os.ReadFile(filepath.Join(output, "install.log"))
		t.Fatalf("locked fixture install failed: %+v\n%s", v.verdict.Checks, log)
	}
	locked := readFixtureJSON[SupplyReport](t, filepath.Join(output, SupplyFindings))
	if len(locked.Findings) != 2 || len(locked.Missing) != 0 {
		t.Fatalf("locked fixture provenance: %+v", locked)
	}
	if len(locked.Executions) != 1 || locked.Executions[0].Event != "postinstall" || locked.Executions[0].Package != "demo" {
		t.Fatalf("locked fixture execution: %+v", locked.Executions)
	}
	for _, variant := range []struct{ name, fixtures, want string }{{"public", "", "public"}, {"hidden", hidden, "swapped"}} {
		copy, _, ok := v.buildCopy(ctx, j.Work(), cfg, variant.name, variant.fixtures)
		if !ok {
			t.Fatalf("offline %s check failed: %+v", variant.name, v.verdict.Checks)
		}
		data, err := os.ReadFile(filepath.Join(copy.Work(), "built-value"))
		if err != nil || string(data) != variant.want {
			t.Fatalf("offline %s used the wrong fixture: %q, %v", variant.name, data, err)
		}
	}
	for _, phase := range []string{"install", "public.build", "hidden.build"} {
		network, ok := v.evidence[phase+"_kernel_network"].(sandbox.Network)
		if !ok || network.VerifyLoopback() != nil {
			t.Fatalf("phase %s has no private network readback: %v", phase, v.evidence[phase+"_kernel_network"])
		}
	}
	if v.network.Denied != 0 || v.network.Gap != 0 {
		t.Fatalf("fixture network coverage: %+v", v.network)
	}
	t.Log("npm ci fetched the locked tarball, ran its fixture hook inside Bubblewrap, and both offline copies used the post-install tree")
}

func TestVerifierInstallAttribution(t *testing.T) {
	bin := os.Getenv("LMARK_TEST_W41_BIN")
	if bin == "" {
		t.Skip("set LMARK_TEST_W41_BIN to exercise bubblewrap with the built lmark binary")
	}
	valid := fixtureTarball(t)
	sum := sha512.Sum512([]byte("different tarball bytes"))
	badSRI := "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
	sum = sha512.Sum512(valid)
	sri := "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
	manifest := `{"dependencies":{"demo":"1.0.0"}}`
	lock := func(integrity string) string {
		return fmt.Sprintf(`{"lockfileVersion":3,"packages":{"":%s,"node_modules/demo":{"version":"1.0.0","resolved":"https://%s%s","integrity":%q}}}`,
			manifest, registryHost, demoTarball, integrity)
	}
	for _, tc := range []struct {
		name, manifest, lock, install, wantInstall, wantLock string
		body                                                 []byte
	}{
		{"empty", `{}`, "", "true", "pass", "pass", valid},
		{"changed", `{}`, `{"lockfileVersion":3,"packages":{"":{}}}`, "printf ' ' >> package-lock.json", "pass", "fail", valid},
		{"bad-integrity", manifest, lock(badSRI), "npm ci --ignore-scripts --fetch-retries=0", "fail", "", valid},
		{"outage", manifest, lock(sri), "npm ci --ignore-scripts --fetch-retries=0", "unverified", "unverified", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			output := filepath.Join(root, "evidence")
			if err := os.Mkdir(output, 0o700); err != nil {
				t.Fatal(err)
			}
			start := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
			toolchain := jail.DefaultToolchain()
			toolchain.Lmark, toolchain.Omp, toolchain.Playwright = bin, "", nil
			v := verification{Options: Options{RunID: fixtureRun, Output: output, RunStart: start}, root: root, tc: toolchain,
				evidence: map[string]any{}, verdict: Verdict{Checks: map[string]Check{}},
				registryTransport: fixtureTransport(t, tc.body, start.Add(-24*time.Hour))}
			j, err := v.newJail("install", false)
			if err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string]string{"package.json": tc.manifest, "package-lock.json": tc.lock} {
				if data != "" {
					if err := os.WriteFile(filepath.Join(j.Work(), name), []byte(data), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			passed := v.install(ctx, j, app.Config{Install: tc.install})
			if passed != (tc.wantLock == "pass") || v.status("install") != tc.wantInstall || v.status("lock") != tc.wantLock {
				log, _ := os.ReadFile(filepath.Join(output, "install.log"))
				t.Fatalf("install attribution: %+v\n%s", v.verdict.Checks, log)
			}
			if tc.name == "empty" {
				observer := readFixtureJSON[RegistryCoverage](t, filepath.Join(output, RegistrySummary))
				if !observer.Complete || observer.Rows != 0 {
					t.Fatalf("empty install reported registry traffic: %+v", observer)
				}
			}
		})
	}
}
