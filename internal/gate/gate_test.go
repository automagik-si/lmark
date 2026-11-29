package gate

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/jail"
)

func TestPixelThreshold(t *testing.T) {
	size := viewport{100, 2}
	img := image.NewRGBA(image.Rect(0, 0, size.w, size.h))
	for i := 0; i < 200; i++ {
		img.SetRGBA(i%100, i/100, color.RGBA{16, 32, 48, 255})
	}
	for i := 0; i < 3; i++ {
		if i > 0 {
			img.SetRGBA(i, 0, color.RGBA{255, 255, 255, 255})
		}
		var shot bytes.Buffer
		if err := png.Encode(&shot, img); err != nil {
			t.Fatal(err)
		}
		counts, err := countPixels(shot.Bytes(), size)
		if err != nil || counts.NonDominant != i || counts.passes() != (i == 2) {
			t.Fatalf("pixel count at %d non-dominant pixels is %+v, %v", i, counts, err)
		}
	}
}

func TestSocketTraceRecordsDeniedAttemptsAndGaps(t *testing.T) {
	base := filepath.Join(t.TempDir(), "serve")
	trace := `socket(AF_INET, SOCK_STREAM|SOCK_CLOEXEC, IPPROTO_TCP) = 5
connect(5, {sa_family=AF_INET, sin_port=htons(18201), sin_addr=inet_addr("127.0.0.1")}, 16) = 0
connect(5, {sa_family=AF_INET, sin_port=htons(18201), sin_addr=inet_addr("192.0.2.1")}, 16) = -1 ENETUNREACH (Network is unreachable)
sendmsg(5, {msg_name={sa_family=AF_INET6, sin6_port=htons(443), inet_pton(AF_INET6, "2001:db8::1", &sin6_addr)}, msg_namelen=28}, 0) = -1 ENETUNREACH (Network is unreachable)
connect(5, {sa_family=AF_UNIX, sun_path="/gate-site.sock"}, 18) = 0
io_uring_setup(64, ...) = -1 EPERM (Operation not permitted)
+++ exited with 0 +++
`
	if err := os.WriteFile(base+".1", []byte(trace), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+".2", []byte("connect(5, 0x7f, 16) = -1 EFAULT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	got := inspectTrace(base, "serve", socketPolicy{tcp: []int{18201}, unix: []string{browserSite}}, &buf)
	if (got != networkSummary{Allowed: 2, Denied: 2, Gap: 2}) {
		t.Fatalf("got %+v\n%s", got, &buf)
	}
	if strings.Contains(buf.String(), "192.0.2.1") {
		t.Fatal("destination address leaked into evidence")
	}
}

func TestRegistryDeniesNonPackageRequests(t *testing.T) {
	log, err := os.CreateTemp(t.TempDir(), "registry")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	r := &registry{log: log}
	for _, tc := range []struct{ method, target string }{
		{"POST", "/some-package"}, {"GET", "https://example.test/some-package"},
		{"GET", "/-/npm/v1/security/advisories/bulk"}, {"GET", "/some-package?secret-marker=1"},
		{"GET", "/some-package/%2e%2e"}, {"GET", "/some-package/-/unexpected-path"},
	} {
		req := httptest.NewRequest(tc.method, tc.target, nil)
		got := httptest.NewRecorder()
		r.ServeHTTP(got, req)
		if got.Code != http.StatusForbidden {
			t.Fatalf("%s %s returned %d", tc.method, tc.target, got.Code)
		}
	}
	if r.denied != 6 || r.allowed != 0 {
		t.Fatalf("allowed %d denied %d", r.allowed, r.denied)
	}
	data, err := os.ReadFile(log.Name())
	if err != nil || bytes.Contains(data, []byte("secret-marker")) {
		t.Fatalf("invalid private registry log: %v", err)
	}
	for _, path := range []string{"/@scope/package", "/foo/-/foo-1.0.0.tgz", "/@scope/pkg/-/pkg-1.0.0.tgz"} {
		if !registryPath(path) {
			t.Fatalf("valid package path rejected: %s", path)
		}
	}
}

func TestLockRequiresObservedRegistryIntegrity(t *testing.T) {
	dir := t.TempDir()
	body := "test package archive"
	registry := &registry{tarballs: map[string]map[string]bool{}}
	path := "/demo/-/demo-1.0.0.tgz"
	registry.copyTarball(&bytes.Buffer{}, strings.NewReader(body), path, int64(len(body)))
	var sri string
	for sum := range registry.tarballs[path] {
		if strings.HasPrefix(sum, "sha512-") {
			sri = sum
		}
	}
	packageJSON := `{"dependencies":{"demo":"1.0.0"}}`
	lockJSON := fmt.Sprintf(`{"lockfileVersion":3,"packages":{"":%s,"node_modules/demo":{"version":"1.0.0","resolved":"https://registry.npmjs.org%s","integrity":%q}}}`, packageJSON, path, sri)
	tree := filepath.Join(dir, "node_modules/demo")
	if err := os.MkdirAll(tree, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"package.json": packageJSON, "package-lock.json": lockJSON, "node_modules/demo/package.json": `{"name":"demo","version":"1.0.0"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := readPackageLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.sources(); err != nil {
		t.Fatal(err)
	}
	if _, err := lock.verify(dir, nil); err == nil {
		t.Fatal("lock verification accepted an unobserved tarball")
	}
	if _, err := lock.verify(dir, map[string]map[string]bool{path: {"sha512-other": true}}); err == nil {
		t.Fatal("lock verification accepted a tarball with different bytes")
	}
	if _, err := lock.verify(dir, registry.tarballs); err != nil {
		t.Fatal(err)
	}
	delete(lock.Packages, "node_modules/demo")
	if err := checkEdges(map[string]bool{}, "", lock.Packages[""].dependencies); err == nil {
		t.Fatal("verification accepted an unresolved direct dependency")
	}
}

func TestSubmittedLockCheck(t *testing.T) {
	for _, tc := range []struct {
		name, filename, contents, status, reason string
	}{
		{"Yarn", "yarn.lock", "", "unverified", "v1 verifies npm lockfile v2/v3 only (found yarn.lock)"},
		{"pnpm", "pnpm-lock.yaml", "", "unverified", "v1 verifies npm lockfile v2/v3 only (found pnpm-lock.yaml)"},
		{"Bun text", "bun.lock", "", "unverified", "v1 verifies npm lockfile v2/v3 only (found bun.lock)"},
		{"Bun binary", "bun.lockb", "", "unverified", "v1 verifies npm lockfile v2/v3 only (found bun.lockb)"},
		{"missing", "", "", "fail", "declared dependencies require a lockfile"},
		{"malformed npm", "package-lock.json", "{", "fail", "expected a resolved npm lockfile version 2 or 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := jail.Jail{Root: t.TempDir()}
			if err := os.Mkdir(j.Work(), 0o700); err != nil {
				t.Fatal(err)
			}
			write := func(name, contents string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(j.Work(), name), []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("package.json", `{"dependencies":{"demo":"1.0.0"}}`)
			if tc.filename != "" {
				write(tc.filename, tc.contents)
			}
			v := verification{verdict: Verdict{Checks: map[string]Check{"install": {Status: "skipped"}}}}
			if v.install(context.Background(), j, app.Config{}) {
				t.Fatal("install continued despite an unusable lock")
			}
			check := v.verdict.Checks["lock"]
			if check.Status != tc.status || check.Reason != tc.reason {
				t.Fatalf("lock check = %+v, want %s with reason %q", check, tc.status, tc.reason)
			}
			if tc.status == "unverified" && check.Observed != tc.filename {
				t.Fatalf("observed lock = %v, want %q", check.Observed, tc.filename)
			}
			if v.status("install") != "skipped" {
				t.Fatal("install check was not skipped")
			}
		})
	}
}

func TestBrowserOrigin(t *testing.T) {
	var buf bytes.Buffer
	o := newObserver("http://127.0.0.1:18201", "public.1440", &buf)
	for _, url := range []string{
		"http://127.0.0.1:18201/data", "ws://127.0.0.1:18201/socket",
		"data:text/plain,ok", "blob:http://127.0.0.1:18201/id",
		"http://127.0.0.1:18202/data", "https://example.test:18201/",
	} {
		o.request("request", url, "")
	}
	if (o.network != networkSummary{Allowed: 4, Denied: 2}) {
		t.Fatalf("got %+v\n%s", o.network, &buf)
	}
}
