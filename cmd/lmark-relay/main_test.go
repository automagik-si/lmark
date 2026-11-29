package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestNullRelayHealth(t *testing.T) {
	cfg, err := parseArgs([]string{"0", "--null-agent", "--log=-", "--stats=-"}, func(key string) string {
		if key == "LMARK_RELAY_UPSTREAM_TCP" {
			return "invalid-upstream"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := newRelay(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		r.Run()
		close(done)
	}()
	t.Cleanup(func() {
		r.Stop()
		<-done
	})
	cl := &http.Client{Timeout: time.Second}
	base := "http://127.0.0.1:" + strconv.Itoa(r.port)
	resp, err := cl.Get(base + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var models struct{ Data []struct{ ID string } }
	if err := json.NewDecoder(resp.Body).Decode(&models); err != nil || resp.StatusCode != http.StatusOK ||
		len(models.Data) != 1 || models.Data[0].ID != "null" {
		t.Fatalf("null health response: status %d, body %+v, error %v", resp.StatusCode, models, err)
	}
	resp, err = cl.Get(base + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("null relay /metrics status = %d", resp.StatusCode)
	}
}

// TestMain doubles as the relay binary: with LMARK_RELAY_TEST_MAIN=1 the test binary runs main's body with its
// arguments, so a test can start a real relay process and send it a real SIGTERM.
func TestMain(m *testing.M) {
	if os.Getenv("LMARK_RELAY_TEST_MAIN") == "1" {
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
	}
	os.Exit(m.Run())
}

func TestParseArgs(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	home := env("HOME", "/home/u")
	def := config{listenPort: 18000, targetPort: 8000, logPath: "/home/u/.local/state/inkling-relay/relay.jsonl",
		statsPath: "/home/u/.local/state/inkling-relay/relay.stats", incusTarget: "gpu-host-os:gpu-workbench",
		incusProject: "arcak-svc"}
	with := func(f func(*config)) config { c := def; f(&c); return c }
	cases := []struct {
		name string
		args []string
		env  func(string) string
		want config
	}{
		{"defaults", nil, home, def},
		{"xdg", nil, env("HOME", "/home/u", "XDG_STATE_HOME", "/x"), with(func(c *config) {
			c.logPath, c.statsPath = "/x/inkling-relay/relay.jsonl", "/x/inkling-relay/relay.stats"
		})},
		{"relative xdg ignored", nil, env("HOME", "/home/u", "XDG_STATE_HOME", "rel"), def},
		{"ports and log", []string{"18011", "8001", "--log", "/tmp/a/r.jsonl"}, home, with(func(c *config) {
			c.listenPort, c.targetPort, c.logPath, c.statsPath = 18011, 8001, "/tmp/a/r.jsonl", "/tmp/a/relay.stats"
		})},
		{"log off", []string{"--log=-"}, home, with(func(c *config) { c.logPath = "" })},
		{"stats off", []string{"--stats", "-"}, home, with(func(c *config) { c.statsPath = "" })},
		{"env", nil, env("HOME", "/home/u", "LMARK_RELAY_LOG", "/e/l.jsonl", "LMARK_RELAY_STATS", "/e/s",
			"LMARK_RELAY_UPSTREAM_TCP", ":9000"), with(func(c *config) {
			c.logPath, c.statsPath, c.upstreamTCP = "/e/l.jsonl", "/e/s", "127.0.0.1:9000"
		})},
		{"flags beat env", []string{"--log", "/f/l", "--upstream-tcp=10.0.0.1:1"},
			env("HOME", "/home/u", "LMARK_RELAY_LOG", "/e/l.jsonl", "LMARK_RELAY_UPSTREAM_TCP", ":9000"),
			with(func(c *config) { c.logPath, c.statsPath, c.upstreamTCP = "/f/l", "/f/relay.stats", "10.0.0.1:1" })},
		{"incus", []string{"--incus-target", "r:i", "--incus-project=p", "0"}, home, with(func(c *config) {
			c.incusTarget, c.incusProject, c.listenPort = "r:i", "p", 0
		})},
	}
	for _, tc := range cases {
		got, err := parseArgs(tc.args, tc.env)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, %v\nwant %+v", tc.name, got, err, tc.want)
		}
	}
	for _, bad := range [][]string{{"--bogus"}, {"--log"}, {"1", "2", "3"}, {"70000"}, {"x"},
		{"--upstream-tcp", "nohostport"}, {"--upstream-tcp", "h:0"}} {
		if _, err := parseArgs(bad, home); err == nil || err == errHelp {
			t.Errorf("%v: no error", bad)
		}
	}
	if _, err := parseArgs([]string{"-h"}, home); err != errHelp {
		t.Errorf("-h: %v", err)
	}
}

// The PUMP string must stay byte for byte the one in gpu-workbench/inkling-relay.py (and serving/ on
// feat/telemetry): sha256 of its template, before the port is substituted.
func TestPumpScript(t *testing.T) {
	sum := sha256.Sum256([]byte(pumpScript))
	if got := hex.EncodeToString(sum[:]); got != "d8a30202b4118d126e567a3e1a1862fbaeb20652ad5a5efe92cc153ad2894f7d" {
		t.Fatalf("PUMP differs from inkling-relay.py (sha256 %s)", got)
	}
	argv := incusArgv("gpu-host-os:gpu-workbench", "arcak-svc", 8000)
	want := []string{"incus", "exec", "-T", "gpu-host-os:gpu-workbench", "--project", "arcak-svc", "--", "python3",
		"-u", "-c"}
	if len(argv) != 11 || !reflect.DeepEqual(argv[:10], want) ||
		!strings.Contains(argv[10], `socket.create_connection(("127.0.0.1", 8000))`) || strings.Contains(argv[10], "%") {
		t.Fatalf("argv %q", argv)
	}
}

// A real relay process: SIGTERM ends it with exit 0 and a logged shutdown, and a restarted relay records the
// previous instance's counters.
func TestSignalShutdownSubprocess(t *testing.T) {
	e := newEngine(t, httpConn(map[string]route{"/v1/models": fixed(
		"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}", true)}))
	dir := t.TempDir()
	logPath, statsPath := filepath.Join(dir, "r.jsonl"), filepath.Join(dir, "r.stats")
	start := func(upstream string) (*exec.Cmd, int) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "0", "0", "--log", logPath, "--stats", statsPath, "--upstream-tcp", upstream)
		cmd.Env = append(os.Environ(), "LMARK_RELAY_TEST_MAIN=1")
		cmd.Stderr = os.Stderr
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		line, err := bufio.NewReader(out).ReadString('\n')
		if err != nil {
			t.Fatalf("startup line: %v", err)
		}
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "relay" || !strings.HasPrefix(f[1], "127.0.0.1:") {
			t.Fatalf("startup line %q", line)
		}
		port, err := strconv.Atoi(strings.TrimPrefix(f[1], "127.0.0.1:"))
		if err != nil {
			t.Fatalf("startup line %q", line)
		}
		return cmd, port
	}
	stop := func(cmd *exec.Cmd) {
		t.Helper()
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("relay exit: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("relay did not exit within 15 s of SIGTERM")
		}
	}
	readLog := func() []event {
		t.Helper()
		raw, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		var evs []event
		for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var ev event
			if err := json.Unmarshal([]byte(ln), &ev); err != nil {
				t.Fatalf("line %q: %v", ln, err)
			}
			evs = append(evs, ev)
		}
		return evs
	}

	p1, port := start(e.addr)
	cl := dialRelay(t, "127.0.0.1:"+strconv.Itoa(port))
	cl.send(get("/v1/models"))
	cl.response("GET") // the connection stays open: the relay closes it on shutdown
	stop(p1)
	evs := readLog()
	k := kinds(evs)
	if k[0] != "relay_start" || k[len(k)-1] != "relay_stop" || indexOf(evs, "req") < 0 ||
		indexOf(evs, "relay_stopping") < indexOf(evs, "req") {
		t.Fatalf("events %v", k)
	}
	if !evs[0].isNull("prev") || evs[0].f("pid") != float64(p1.Process.Pid) {
		t.Fatalf("relay_start %v", evs[0])
	}
	c := ofKind(evs, "close")
	if len(c) != 1 || c[0].s("side") != "relay" || c[0].s("how") != "relay-shutdown" || c[0]["mid_response"] != false {
		t.Fatalf("close %v", c)
	}
	if len(ofKind(evs, "drop")) != 0 {
		t.Fatal("an idle connection closed by shutdown is not a drop")
	}

	p2, _ := start("127.0.0.1:1")
	stop(p2)
	starts := ofKind(readLog(), "relay_start")
	if len(starts) != 2 {
		t.Fatalf("relay_start lines %v", starts)
	}
	prev := starts[1].m("prev")
	if prev.f("pid") != float64(p1.Process.Pid) || prev["alive"] != false || prev.f("reqs_total") != 1 ||
		prev.f("conns_active") != 0 || prev.f("drops_total") != 0 || prev.f("last_down_ms") == 0 {
		t.Fatalf("prev %v", prev)
	}
}
