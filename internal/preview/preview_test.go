package preview

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const validConfig = `{"install":"true","build":"true","test":"false","serve":"exec app","port":0,"entry":"/home?q=one"}`

func TestParseConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		valid   bool
		missing []string
	}{
		{"valid", validConfig, true, []string{}},
		{"fixed port", strings.Replace(validConfig, ":0,", ":8080,", 1), true, []string{}},
		{"not an object", "null", false, []string{}},
		{"malformed", "{", false, []string{}},
		{"absent keys", `{"install":"true","build":"true"}`, false, []string{"test", "serve", "port", "entry"}},
		{"null command", strings.Replace(validConfig, `"false"`, "null", 1), false, []string{}},
		{"empty command", strings.Replace(validConfig, `"false"`, `" "`, 1), false, []string{}},
		{"string port", strings.Replace(validConfig, ":0,", `:"0",`, 1), false, []string{}},
		{"large port", strings.Replace(validConfig, ":0,", ":65536,", 1), false, []string{}},
		{"absolute URL", strings.Replace(validConfig, "/home?q=one", "http://example.test/", 1), false, []string{}},
		{"scheme-relative URL", strings.Replace(validConfig, "/home?q=one", "//example.test/", 1), false, []string{}},
		{"fragment", strings.Replace(validConfig, "/home?q=one", "/home#hash", 1), false, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, status, err := parseConfig([]byte(tc.input))
			if !status.Present || status.Valid != tc.valid || (err == nil) != tc.valid || !reflect.DeepEqual(status.MissingKeys, tc.missing) {
				t.Fatalf("status %+v, error %v", status, err)
			}
			if tc.valid && (cfg.Install != "true" || cfg.Test != "false" || cfg.Entry != "/home?q=one") {
				t.Fatalf("wrong config %+v", cfg)
			}
		})
	}
}

func TestReadConfig(t *testing.T) {
	work := t.TempDir()
	_, got, err := readConfig(work)
	if err == nil || got.Present || got.Valid {
		t.Fatalf("missing config returned %+v, %v", got, err)
	}
	if err := os.Symlink("/dev/null", filepath.Join(work, "lmark.json")); err != nil {
		t.Fatal(err)
	}
	_, got, err = readConfig(work)
	if err == nil || !got.Present || got.Valid {
		t.Fatalf("non-regular config returned %+v, %v", got, err)
	}
}

func TestGate(t *testing.T) {
	ok, nonzero, noContent, status := 0, 1, 204, 200
	passing := result{
		Config: configCheck{Valid: true}, Install: commandResult{Exit: &ok}, Build: commandResult{Exit: &ok},
		Serve: serveResult{Started: true, Status: &status},
	}
	g := passing.gate()
	if !g.Passed || g.Version != "preview-check/1" || len(g.Checks) != 5 {
		t.Fatalf("passing gate %+v", g)
	}
	for _, tc := range []struct {
		name  string
		setup func(*result)
	}{
		{"lmark_json.valid", func(r *result) { r.Config.Valid = false }},
		{"install.exit", func(r *result) { r.Install.Exit = &nonzero }},
		{"build.exit", func(r *result) { r.Build.Exit = nil }},
		{"serve.started", func(r *result) { r.Serve.Started = false }},
		{"serve.entry_status", func(r *result) { r.Serve.Status = &noContent }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := passing
			tc.setup(&r)
			g := r.gate()
			if g.Passed || g.Checks[tc.name] {
				t.Fatalf("passing gate with failing check: %+v", g)
			}
			for check, ok := range g.Checks {
				if check != tc.name && !ok {
					t.Fatalf("unexpected failing check %s", check)
				}
			}
		})
	}
}

func TestListen(t *testing.T) {
	addr := netip.MustParseAddr("127.0.0.1")
	first, err := listen(addr, firstPort, lastPort)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	port := first.Addr().(*net.TCPAddr).Port
	if port < firstPort || port > lastPort {
		t.Fatalf("port %d outside preview range", port)
	}
	if l, err := listen(addr, port, port); err == nil {
		l.Close()
		t.Fatal("selected occupied port")
	}
	second, err := listen(addr, firstPort, lastPort)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if second.Addr().String() == first.Addr().String() {
		t.Fatal("listeners use the same address")
	}
}

func TestPrivateAddress(t *testing.T) {
	for _, addr := range []string{"0.0.0.0", "::", "192.0.2.1", "example.test", "127.0.0.1:18100"} {
		if _, err := privateAddress(addr); err == nil {
			t.Errorf("accepted %q", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1", "::1", "172.16.0.10", "100.64.0.10", "fd7a:115c:a1e0::1"} {
		if _, err := privateAddress(addr); err != nil {
			t.Error(err)
		}
	}
}

func TestFirstOwnerOpen(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "access.log"))
	if err != nil {
		t.Fatal(err)
	}
	initial := result{}
	if err := writeState(dir, initial); err != nil {
		t.Fatal(err)
	}
	writes := 0
	log := accessLog{file: f, onOpen: func(ts string) error {
		writes++
		state := initial
		state.FirstOwnerOpen = &ts
		return writeState(dir, state)
	}}
	defer log.close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/deep" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	target, _ := url.Parse(upstream.URL)
	site := siteHandler(target, &http.Transport{}, &log)
	page := sessionHandler([]byte("jailed, unofficial"))

	// The readiness client and session page never pass through the site handler.
	upstream.Config.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/ready", nil))
	page.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/session.html", nil))
	before, err := readJSON[result](filepath.Join(dir, "preview.json"))
	if err != nil || before.FirstOwnerOpen != nil || writes != 0 {
		t.Fatalf("readiness or session set first_owner_open: %+v, %v", before, err)
	}
	first := httptest.NewRecorder()
	site.ServeHTTP(first, httptest.NewRequest("GET", "/deep?q=1", nil))
	last := httptest.NewRecorder()
	site.ServeHTTP(last, httptest.NewRequest("HEAD", "/", nil))
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	var opened, other accessEvent
	if err := dec.Decode(&opened); err != nil {
		t.Fatal(err)
	}
	if err := dec.Decode(&other); err != nil {
		t.Fatal(err)
	}
	got, err := readJSON[result](filepath.Join(dir, "preview.json"))
	if err != nil || got.FirstOwnerOpen == nil || *got.FirstOwnerOpen != opened.Time || writes != 1 {
		t.Fatalf("first open %+v, first event %+v, writes %d, err %v", got, opened, writes, err)
	}
	if first.Code != 201 || last.Code != 200 || opened.Status != 201 || opened.Method != "GET" ||
		opened.Path != "/deep" || opened.Source == "" || other.Method != "HEAD" || other.Path != "/" || dec.More() {
		t.Fatalf("unexpected access events: %s", data)
	}
}
