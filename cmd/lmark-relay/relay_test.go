package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"automagik.si/lmark/internal/telemetry"
)

// ---- events ----

type event map[string]any

func (e event) s(k string) string  { v, _ := e[k].(string); return v }
func (e event) f(k string) float64 { v, _ := e[k].(float64); return v }
func (e event) m(k string) event   { v, _ := e[k].(map[string]any); return event(v) }

func (e event) isNull(k string) bool {
	v, ok := e[k]
	return ok && v == nil
}

func ofKind(evs []event, kind string) []event {
	var out []event
	for _, e := range evs {
		if e.s("ev") == kind {
			out = append(out, e)
		}
	}
	return out
}

func indexOf(evs []event, kind string) int {
	for i, e := range evs {
		if e.s("ev") == kind {
			return i
		}
	}
	return -1
}

func kinds(evs []event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.s("ev"))
	}
	return out
}

func byKind(evs []event) map[string][]map[string]any {
	out := map[string][]map[string]any{}
	for _, e := range evs {
		out[e.s("ev")] = append(out[e.s("ev")], map[string]any(e))
	}
	return out
}

func mustTime(t *testing.T, sec float64) time.Time {
	t.Helper()
	whole := math.Floor(sec)
	return time.Unix(int64(whole), int64(math.Round((sec-whole)*1e9)))
}

// ---- relay harness ----

type harness struct {
	t                  *testing.T
	r                  *Relay
	addr               string
	logPath, statsPath string

	mu      sync.Mutex
	events  []event
	notify  chan struct{}
	runDone chan struct{}
}

func newHarness(t *testing.T, mod func(*config)) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{t: t, logPath: filepath.Join(dir, "state", "relay.jsonl"),
		statsPath: filepath.Join(dir, "state", "relay.stats"), notify: make(chan struct{}, 1),
		runDone: make(chan struct{})}
	cfg := config{listenPort: 0, targetPort: 8000, logPath: h.logPath, statsPath: h.statsPath,
		incusTarget: "test:none", incusProject: "none", observe: h.observe}
	if mod != nil {
		mod(&cfg)
	}
	r, err := newRelay(cfg, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	h.r = r
	h.addr = fmt.Sprintf("127.0.0.1:%d", r.port)
	go func() {
		r.Run()
		close(h.runDone)
	}()
	t.Cleanup(h.stop)
	return h
}

func (h *harness) observe(line []byte) {
	var ev event
	if err := json.Unmarshal(line, &ev); err != nil {
		h.t.Errorf("bad log line %q: %v", line, err)
		return
	}
	h.mu.Lock()
	h.events = append(h.events, ev)
	h.mu.Unlock()
	select {
	case h.notify <- struct{}{}:
	default:
	}
}

func (h *harness) snapshot() []event {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]event(nil), h.events...)
}

func (h *harness) waitFor(desc string, pred func([]event) bool) []event {
	h.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		evs := h.snapshot()
		if pred(evs) {
			return evs
		}
		select {
		case <-h.notify:
		case <-deadline:
			h.t.Fatalf("timed out waiting for %s; events: %v", desc, kinds(evs))
		}
	}
}

func count(kind string, n int) func([]event) bool {
	return func(evs []event) bool { return len(ofKind(evs, kind)) >= n }
}

func (h *harness) stop() {
	h.r.Stop()
	select {
	case <-h.runDone:
	case <-time.After(10 * time.Second):
		h.t.Fatal("relay did not stop within 10 s")
	}
}

var lineShape = regexp.MustCompile(`^\{"ev":"[a-z_]+","t":\d{10}\.\d{4}[,}]`)

// final stops the relay and returns every event, after checking that the log file holds exactly the observed
// lines, each with "ev" and a 4-decimal "t" first, from relay_start to relay_stop.
func (h *harness) final() []event {
	h.t.Helper()
	h.stop()
	evs := h.snapshot()
	raw, err := os.ReadFile(h.logPath)
	if err != nil {
		h.t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != len(evs) {
		h.t.Fatalf("log file has %d lines, observed %d events", len(lines), len(evs))
	}
	for i, ln := range lines {
		if !lineShape.MatchString(ln) {
			h.t.Fatalf("line %d shape: %s", i, ln)
		}
		var ev event
		if err := json.Unmarshal([]byte(ln), &ev); err != nil || !reflect.DeepEqual(ev, evs[i]) {
			h.t.Fatalf("line %d differs from the observed event: %s", i, ln)
		}
	}
	if len(evs) < 3 || evs[0].s("ev") != "relay_start" || evs[len(evs)-1].s("ev") != "relay_stop" ||
		evs[len(evs)-1].f("active") != 0 {
		h.t.Fatalf("log must run from relay_start to relay_stop: %v", kinds(evs))
	}
	return evs
}

func (h *harness) stats() telemetry.RelayStats {
	h.t.Helper()
	st, err := telemetry.ReadRelayStats(h.statsPath)
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

// ---- fake engines ----

type countingConn struct {
	net.Conn
	n *atomic.Int64
}

func (c *countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// engine is a raw TCP server; handle owns each connection.
type engine struct {
	addr  string
	port  int
	got   atomic.Int64 // bytes received, all connections
	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func newEngine(t *testing.T, handle func(c net.Conn)) *engine {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{addr: ln.Addr().String(), port: ln.Addr().(*net.TCPAddr).Port, conns: map[net.Conn]struct{}{}}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			e.mu.Lock()
			e.conns[c] = struct{}{}
			e.mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				handle(&countingConn{Conn: c, n: &e.got})
			}()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		e.mu.Lock()
		for c := range e.conns {
			c.Close()
		}
		e.mu.Unlock()
		wg.Wait()
	})
	return e
}

type route func(c net.Conn, req *http.Request) (keepOpen bool)

// httpConn serves requests in order (keep-alive and pipelined), each by its path's route.
func httpConn(routes map[string]route) func(net.Conn) {
	return func(c net.Conn) {
		br := bufio.NewReader(c)
		for {
			req, err := http.ReadRequest(br)
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, req.Body)
			rt := routes[req.URL.Path]
			if rt == nil {
				rt = fixed("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n", true)
			}
			if !rt(c, req) {
				return
			}
		}
	}
}

// fixed writes resp; a "|" in it splits it into writes 15 ms apart.
func fixed(resp string, keep bool) route {
	return func(c net.Conn, _ *http.Request) bool {
		for i, p := range strings.Split(resp, "|") {
			if i > 0 {
				time.Sleep(15 * time.Millisecond)
			}
			if _, err := io.WriteString(c, p); err != nil {
				return false
			}
		}
		return keep
	}
}

const sseHead = "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n"

// dropRoute: the server closes mid-stream.
func dropRoute(c net.Conn, _ *http.Request) bool {
	_, _ = io.WriteString(c, sseHead)
	time.Sleep(50 * time.Millisecond)
	_, _ = io.WriteString(c, chunk(`data: {"id":"chatcmpl-drop","choices":[{"delta":{"role":"assistant"}}]}`+"\n\n"))
	time.Sleep(30 * time.Millisecond)
	return false
}

// slowRoute streams for up to 10 s, until a write fails.
func slowRoute(c net.Conn, _ *http.Request) bool {
	_, _ = io.WriteString(c, sseHead)
	_, _ = io.WriteString(c, chunk(`data: {"id":"chatcmpl-slow","choices":[{"delta":{"role":"assistant"}}]}`+"\n\n"))
	for i := 0; i < 400; i++ {
		time.Sleep(25 * time.Millisecond)
		if _, err := io.WriteString(c, chunk(`data: {"choices":[{"delta":{"content":"x"}}]}`+"\n\n")); err != nil {
			return false
		}
	}
	return false
}

const modelsJSON = `{"object":"list","data":[{"id":"inkling","object":"model"}]}`

// sseEngine is a net/http engine: /v1/models, /health and a streamed /v1/chat/completions whose headers come
// before the first event. With a pacing channel, the client releases each stage
// after receiving the previous one. Other tests use the timed engine fixture.
func sseEngine(t *testing.T, pace <-chan struct{}) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, modelsJSON)
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fl := w.(http.Flusher)
		fl.Flush()
		pause := func(delay time.Duration) bool {
			if pace == nil {
				time.Sleep(delay)
				return true
			}
			select {
			case <-pace:
				return true
			case <-r.Context().Done():
				return false
			}
		}
		if !pause(200 * time.Millisecond) {
			return
		}
		send := func(s string) {
			_, _ = io.WriteString(w, "data: "+s+"\n\n")
			fl.Flush()
		}
		send(`{"id":"chatcmpl-abc","choices":[{"delta":{"role":"assistant"},"finish_reason":null}]}`)
		for i := 0; i < 3; i++ {
			if !pause(50 * time.Millisecond) {
				return
			}
			send(`{"id":"chatcmpl-abc","choices":[{"delta":{"content":"tok"},"finish_reason":null}]}`)
		}
		send(`{"id":"chatcmpl-abc","choices":[{"delta":{},"finish_reason":"stop"}]}`)
		send(`{"id":"chatcmpl-abc","choices":[],"usage":{"prompt_tokens":120,"total_tokens":123,` +
			`"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":100},` +
			`"completion_tokens_details":{"reasoning_tokens":1}}}`)
		send("[DONE]")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// ---- client ----

type client struct {
	t    *testing.T
	c    *net.TCPConn
	br   *bufio.Reader
	sent int64
	got  int64
}

type clientReader struct{ c *client }

func (r clientReader) Read(p []byte) (int, error) {
	n, err := r.c.c.Read(p)
	r.c.got += int64(n)
	return n, err
}

func dialRelay(t *testing.T, addr string) *client {
	t.Helper()
	nc, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, c: nc.(*net.TCPConn)}
	c.br = bufio.NewReaderSize(clientReader{c}, 64<<10)
	_ = c.c.SetDeadline(time.Now().Add(20 * time.Second))
	t.Cleanup(func() { c.c.Close() })
	return c
}

func (c *client) port() int { return c.c.LocalAddr().(*net.TCPAddr).Port }

func (c *client) send(s string) {
	c.t.Helper()
	n, err := io.WriteString(c.c, s)
	c.sent += int64(n)
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) response(method string) []byte {
	c.t.Helper()
	resp, err := http.ReadResponse(c.br, &http.Request{Method: method})
	if err != nil {
		c.t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return b
}

// readUntil reads until the bytes read so far contain s.
func (c *client) readUntil(s string) []byte {
	c.t.Helper()
	var got []byte
	buf := make([]byte, 4096)
	for !bytes.Contains(got, []byte(s)) {
		n, err := c.br.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			c.t.Fatalf("read until %q: %v (got %q)", s, err, got)
		}
	}
	return got
}

// rest reads to EOF.
func (c *client) rest() []byte {
	c.t.Helper()
	b, err := io.ReadAll(c.br)
	if err != nil {
		c.t.Fatal(err)
	}
	return b
}

func post(path, body string, extra ...string) string {
	return "POST " + path + " HTTP/1.1\r\nHost: relay\r\nContent-Type: application/json\r\n" +
		strings.Join(extra, "") + "Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
}

func get(path string, extra ...string) string {
	return "GET " + path + " HTTP/1.1\r\nHost: relay\r\n" + strings.Join(extra, "") + "\r\n"
}

const chatBody = `{"model":"inkling","stream":true,"messages":[{"role":"user","content":"hi"}]}`

func checkUsage(t *testing.T, rec event) {
	t.Helper()
	want := map[string]any{"prompt_tokens": 120.0, "completion_tokens": 3.0, "cached_tokens": 100.0,
		"reasoning_tokens": 1.0, "total_tokens": 123.0}
	if !reflect.DeepEqual(map[string]any(rec.m("usage")), want) || rec.s("id") != "chatcmpl-abc" ||
		rec.s("finish_reason") != "stop" || rec["sse_done"] != true || rec["complete"] != true {
		t.Fatalf("stream record %v", rec)
	}
}

// ---- tests ----

func TestSSEStream(t *testing.T) {
	pace := make(chan struct{}, 4)
	srv := sseEngine(t, pace)
	up := srv.Listener.Addr().String()
	h := newHarness(t, func(c *config) { c.upstreamTCP = up })
	cl := dialRelay(t, h.addr)
	cl.send(post("/v1/chat/completions", chatBody, "Connection: close\r\n"))
	resp, err := http.ReadResponse(cl.br, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Each read must finish before the upstream sends more bytes. A relay
	// that collects the response (or even the first two events) times out.
	headersRead := epochOf(time.Now())
	bodyReader := bufio.NewReader(resp.Body)
	var body []byte
	var firstRead epoch
	for i := 0; i < 4; i++ {
		pace <- struct{}{}
		line, err := bodyReader.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "data: ") {
			t.Fatalf("read SSE event %d before releasing the next event: %q, %v", i, line, err)
		}
		separator, err := bodyReader.ReadString('\n')
		if err != nil || separator != "\n" {
			t.Fatalf("read SSE event %d separator: %q, %v", i, separator, err)
		}
		body = append(body, line+separator...)
		if i == 0 {
			firstRead = epochOf(time.Now())
		}
	}
	tail, err := io.ReadAll(bodyReader)
	if err != nil || !bytes.Contains(tail, []byte("data: [DONE]\n\n")) {
		t.Fatalf("read end of SSE stream: %q, %v", tail, err)
	}
	body = append(body, tail...)
	if extra := cl.rest(); len(extra) != 0 {
		t.Fatalf("bytes after the response: %q", extra)
	}
	evs := h.final()

	start := evs[0]
	if start.f("pid") != float64(os.Getpid()) || start.s("version") != "go-1" || start.f("listen") != float64(h.r.port) ||
		start.s("target") != up || !start.isNull("prev") {
		t.Fatalf("relay_start %v", start)
	}
	open := ofKind(evs, "open")
	if len(open) != 1 || open[0].f("c") != 1 || open[0].f("peer") != float64(cl.port()) || open[0].f("active") != 1 {
		t.Fatalf("open %v", open)
	}
	reqs := ofKind(evs, "req")
	if len(reqs) != 1 {
		t.Fatalf("req events %v", reqs)
	}
	r := reqs[0]
	if r.f("c") != 1 || r.f("n") != 1 || r.s("method") != "POST" || r.s("path") != "/v1/chat/completions" ||
		r.f("status") != 200 || r.f("req_body") != float64(len(chatBody)) || r.f("resp_body") != float64(len(body)) {
		t.Fatalf("req %v (body %d)", r, len(body))
	}
	checkUsage(t, r)
	ts := func(k string) float64 { return r.f(k) }
	if !(ts("t_start") > 0 && ts("t_start") <= ts("t_sent") && ts("t_sent") <= ts("t_resp") &&
		ts("t_resp") <= ts("t_first_body") && ts("t_first_body") <= ts("t_end")) {
		t.Fatalf("timestamps out of order: %v", r)
	}
	// The client acknowledgments define the upstream release boundaries.
	// The event log rounds epoch timestamps to four decimal places.
	const rounding = 0.00005
	if ts("t_resp") > float64(headersRead)+rounding || ts("t_first_body") < float64(headersRead)-rounding ||
		ts("t_first_body") > float64(firstRead)+rounding || ts("t_end") < float64(firstRead)-rounding {
		t.Fatalf("relay timestamps cross upstream release boundaries: %v", r)
	}
	closes := ofKind(evs, "close")
	if len(closes) != 1 {
		t.Fatalf("close %v", closes)
	}
	c := closes[0]
	if c.s("how") != "down-eof" || c.s("side") != "server" || c["mid_response"] != false || c.f("reqs") != 1 ||
		c.f("up") != float64(cl.sent) || c.f("down") != float64(cl.got) || !c.isNull("pump_rc") ||
		c.f("active") != 0 || !c.isNull("unparsed") || c.isNull("dur_s") || c.f("dur_s") < 0 {
		t.Fatalf("close %v (sent %d, got %d)", c, cl.sent, cl.got)
	}
	for _, k := range []string{"drop", "abort", "unparsed", "pump_error"} {
		if len(ofKind(evs, k)) != 0 {
			t.Fatalf("unexpected %s: %v", k, ofKind(evs, k))
		}
	}
	st := h.stats()
	if st.PID != uint64(os.Getpid()) || st.StartMS == 0 || st.ConnsTotal != 1 || st.ConnsActive != 0 ||
		st.ReqsTotal != 1 || st.DropsTotal != 0 || st.AbortsTotal != 0 || st.BytesUp != uint64(cl.sent) ||
		st.BytesDown != uint64(cl.got) || st.LastUpMS == 0 || st.LastDownMS < st.LastUpMS ||
		st.UpdatedMS < st.LastDownMS {
		t.Fatalf("stats %+v (sent %d, got %d)", st, cl.sent, cl.got)
	}
	if st.LastDownMS < uint64(ts("t_end")*1000)-1 {
		t.Fatalf("last_down_ms %d before t_end %.4f", st.LastDownMS, ts("t_end"))
	}
}

func TestKeepAliveTwoRequests(t *testing.T) {
	srv := sseEngine(t, nil)
	h := newHarness(t, func(c *config) { c.upstreamTCP = srv.Listener.Addr().String() })
	cl := dialRelay(t, h.addr)
	cl.send(get("/v1/models"))
	if b := cl.response("GET"); string(b) != modelsJSON {
		t.Fatalf("models %q", b)
	}
	cl.send(post("/v1/chat/completions", chatBody))
	if b := cl.response("POST"); !bytes.Contains(b, []byte("[DONE]")) {
		t.Fatalf("stream %q", b)
	}
	_ = cl.c.CloseWrite()
	if extra := cl.rest(); len(extra) != 0 {
		t.Fatalf("bytes after the responses: %q", extra)
	}
	evs := h.final()
	if n := len(ofKind(evs, "open")); n != 1 {
		t.Fatalf("%d connections, want 1", n)
	}
	reqs := ofKind(evs, "req")
	if len(reqs) != 2 {
		t.Fatalf("req events %v", reqs)
	}
	if r := reqs[0]; r.f("n") != 1 || r.s("method") != "GET" || r.s("path") != "/v1/models" || r.f("status") != 200 ||
		r.f("resp_body") != float64(len(modelsJSON)) || r.s("id") != "inkling" || r["complete"] != true {
		t.Fatalf("first req %v", r)
	}
	if r := reqs[1]; r.f("n") != 2 || r.s("method") != "POST" || r.f("t_start") < reqs[0].f("t_end") {
		t.Fatalf("second req %v", r)
	}
	checkUsage(t, reqs[1])
	c := ofKind(evs, "close")[0]
	if c.s("how") != "up-eof" || c.s("side") != "client" || c["mid_response"] != false || c.f("reqs") != 2 ||
		c.f("up") != float64(cl.sent) || c.f("down") != float64(cl.got) {
		t.Fatalf("close %v", c)
	}
	if len(ofKind(evs, "drop"))+len(ofKind(evs, "abort")) != 0 {
		t.Fatal("a keep-alive connection closed with nothing pending is neither a drop nor an abort")
	}
	if st := h.stats(); st.ReqsTotal != 2 || st.ConnsTotal != 1 {
		t.Fatalf("stats %+v", st)
	}
}

type exchange struct {
	req, resp string // resp: "|" splits it into separate writes
	want      wantRec
}

func TestBodyFraming(t *testing.T) {
	cases := []struct {
		name           string
		ex             []exchange
		closeDelimited bool // the last response ends with the engine closing
	}{
		{name: "content-length", ex: []exchange{
			{get("/cl"), "HTTP/1.1 200 OK\r\nContent-Length: 11\r\n\r\nhello| world",
				wantRec{method: "GET", path: "/cl", status: 200, respBody: 11}},
			{post("/cl-up", "hello"), "HTTP/1.1 201 Created\r\nContent-Length: 0\r\n\r\n",
				wantRec{method: "POST", path: "/cl-up", status: 201, reqBody: 5}},
		}},
		{name: "chunked", ex: []exchange{
			{"POST /chunked HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n4;a=b\r\nabcd\r\n3\r\nefg\r\n0\r\nX-T: 1\r\n\r\n",
				"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5;ext=1\r\nhel|lo\r\n6\r\n world\r|\n0\r\nX-Trailer: y\r\n\r\n",
				wantRec{method: "POST", path: "/chunked", status: 200, reqBody: 7, respBody: 11}},
		}},
		{name: "close-delimited", closeDelimited: true, ex: []exchange{
			{get("/close"), "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nhello |world",
				wantRec{method: "GET", path: "/close", status: 200, respBody: 11}},
		}},
		{name: "1xx interim", ex: []exchange{
			{post("/continue", "abc", "Expect: 100-continue\r\n"),
				"HTTP/1.1 100 Continue\r\n\r\n|HTTP/1.1 103 Early Hints\r\nLink: </s.css>\r\n\r\n|HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok",
				wantRec{method: "POST", path: "/continue", status: 200, reqBody: 3, respBody: 2}},
		}},
		{name: "HEAD 204 304 pipelined", ex: []exchange{
			{"HEAD /head HTTP/1.1\r\nHost: x\r\n\r\n", "HTTP/1.1 200 OK\r\nContent-Length: 11\r\n\r\n",
				wantRec{method: "HEAD", path: "/head", status: 200}},
			{get("/nocontent"), "HTTP/1.1 204 No Content\r\n\r\n",
				wantRec{method: "GET", path: "/nocontent", status: 204}},
			{get("/notmod"), "HTTP/1.1 304 Not Modified\r\nETag: \"x\"\r\nContent-Length: 50\r\n\r\n",
				wantRec{method: "GET", path: "/notmod", status: 304}},
			{get("/after"), "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok",
				wantRec{method: "GET", path: "/after", status: 200, respBody: 2}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routes := map[string]route{}
			var reqs, expect strings.Builder
			var want []wantRec
			for i, x := range tc.ex {
				path := x.want.path
				routes[path] = fixed(x.resp, !(tc.closeDelimited && i == len(tc.ex)-1))
				reqs.WriteString(x.req)
				expect.WriteString(strings.ReplaceAll(x.resp, "|", ""))
				want = append(want, x.want)
			}
			e := newEngine(t, httpConn(routes))
			h := newHarness(t, func(c *config) { c.upstreamTCP = e.addr })
			cl := dialRelay(t, h.addr)
			cl.send(reqs.String()) // pipelined: all requests in one write
			got := make([]byte, expect.Len())
			if _, err := io.ReadFull(cl.br, got); err != nil {
				t.Fatal(err)
			}
			if string(got) != expect.String() {
				t.Fatalf("client got %q, want %q", got, expect.String())
			}
			if !tc.closeDelimited {
				_ = cl.c.CloseWrite()
			}
			if extra := cl.rest(); len(extra) != 0 {
				t.Fatalf("extra bytes %q", extra)
			}
			evs := h.final()
			checkRecords(t, tc.name, byKind(evs), want, 1)
			c := ofKind(evs, "close")[0]
			how, side := "up-eof", "client"
			if tc.closeDelimited {
				how, side = "down-eof", "server"
			}
			if c.s("how") != how || c.s("side") != side || c["mid_response"] != false ||
				c.f("reqs") != float64(len(want)) || c.f("up") != float64(cl.sent) || c.f("down") != float64(cl.got) {
				t.Fatalf("close %v", c)
			}
			if e.got.Load() != cl.sent {
				t.Fatalf("engine received %d bytes, client sent %d", e.got.Load(), cl.sent)
			}
		})
	}
}

func TestServerClosesMidStream(t *testing.T) {
	e := newEngine(t, httpConn(map[string]route{"/drop": dropRoute}))
	h := newHarness(t, func(c *config) { c.upstreamTCP = e.addr })
	cl := dialRelay(t, h.addr)
	cl.send(post("/drop", "{}"))
	resp, err := http.ReadResponse(cl.br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Fatal("the cut stream read as complete")
	}
	h.waitFor("drop", count("drop", 1))
	evs := h.final()
	d := ofKind(evs, "drop")
	if len(d) != 1 || len(ofKind(evs, "abort")) != 0 {
		t.Fatalf("drops %v aborts %v", d, ofKind(evs, "abort"))
	}
	rec := d[0].m("req")
	if d[0].f("c") != 1 || d[0].s("side") != "server" || d[0].s("how") != "down-eof" || !d[0].isNull("pump_rc") ||
		rec.s("path") != "/drop" || rec.s("method") != "POST" || rec.f("status") != 200 || rec["complete"] != false ||
		rec.f("t_resp") == 0 || rec.f("t_first_body") == 0 || !rec.isNull("t_end") || rec.s("id") != "chatcmpl-drop" {
		t.Fatalf("drop %v", d[0])
	}
	if c := ofKind(evs, "close")[0]; c["mid_response"] != true || c.s("side") != "server" {
		t.Fatalf("close %v", c)
	}
	if indexOf(evs, "close") > indexOf(evs, "drop") {
		t.Fatal("drop logged before its close")
	}
	if st := h.stats(); st.DropsTotal != 1 || st.AbortsTotal != 0 || st.ReqsTotal != 0 {
		t.Fatalf("stats %+v", st)
	}
}

func TestClientDisconnectsMidStream(t *testing.T) {
	e := newEngine(t, httpConn(map[string]route{"/slow": slowRoute}))
	h := newHarness(t, func(c *config) { c.upstreamTCP = e.addr })
	cl := dialRelay(t, h.addr)
	cl.send(post("/slow", "{}"))
	cl.readUntil(`"role"`)
	_ = cl.c.Close()
	h.waitFor("abort", count("abort", 1))
	evs := h.final()
	a := ofKind(evs, "abort")
	if len(a) != 1 || len(ofKind(evs, "drop")) != 0 {
		t.Fatalf("aborts %v drops %v", a, ofKind(evs, "drop"))
	}
	if how := a[0].s("how"); a[0].s("side") != "client" || (how != "up-eof" && how != "client-error") ||
		a[0].m("req").s("path") != "/slow" || a[0].m("req")["complete"] != false {
		t.Fatalf("abort %v", a[0])
	}
	if st := h.stats(); st.AbortsTotal != 1 || st.DropsTotal != 0 {
		t.Fatalf("stats %+v", st)
	}
}

func TestShutdownWithOpenStream(t *testing.T) {
	py, pyErr := exec.LookPath("python3")
	variants := []struct {
		name   string
		proc   bool
		wantRC any
	}{{"tcp", false, nil}, {"process pump", true, -9.0}}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			if v.proc && pyErr != nil {
				t.Skip("python3 not found")
			}
			e := newEngine(t, httpConn(map[string]route{"/slow": slowRoute,
				"/ok": fixed("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok", true)}))
			h := newHarness(t, func(c *config) {
				if v.proc {
					c.pumpArgv = []string{py, "-u", "-c", fmt.Sprintf(pumpScript, e.port)}
				} else {
					c.upstreamTCP = e.addr
				}
			})
			idle := dialRelay(t, h.addr) // a kept-alive connection with nothing pending
			idle.send(get("/ok"))
			idle.response("GET")
			cl := dialRelay(t, h.addr)
			cl.send(post("/slow", "{}"))
			cl.readUntil(`"role"`)
			h.waitFor("first req", count("req", 1))
			h.r.Stop()
			_ = cl.c.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := io.ReadAll(cl.br); err != nil && !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("client did not see the connection end: %v", err)
			}
			evs := h.final()
			stopping := indexOf(evs, "relay_stopping")
			if stopping < 0 || evs[stopping].f("active") != 2 {
				t.Fatalf("relay_stopping: %v", kinds(evs))
			}
			closes := ofKind(evs, "close")
			if len(closes) != 2 {
				t.Fatalf("closes %v", closes)
			}
			for _, c := range closes {
				if c.s("how") != "relay-shutdown" || c.s("side") != "relay" || !reflect.DeepEqual(c["pump_rc"], v.wantRC) {
					t.Fatalf("close %v", c)
				}
				if c["mid_response"] != (c.f("c") == 2) {
					t.Fatalf("close %v: only the streaming connection is mid-response", c)
				}
			}
			d := ofKind(evs, "drop")
			if len(d) != 1 || d[0].f("c") != 2 || d[0].s("side") != "relay" || d[0].s("how") != "relay-shutdown" ||
				d[0].m("req").s("path") != "/slow" || !reflect.DeepEqual(d[0]["pump_rc"], v.wantRC) {
				t.Fatalf("drop %v", d)
			}
			for i, ev := range evs {
				if k := ev.s("ev"); (k == "close" || k == "drop") && i < stopping {
					t.Fatalf("%s before relay_stopping: %v", k, kinds(evs))
				}
			}
			if st := h.stats(); st.DropsTotal != 1 || st.ConnsActive != 0 || st.ConnsTotal != 2 {
				t.Fatalf("stats %+v", st)
			}
		})
	}
}

func TestGarbage(t *testing.T) {
	t.Run("request", func(t *testing.T) {
		garbage := "\x16\x03\x01\x02\x00\x01\x00\x01\xfc\x03\x03" + strings.Repeat("\x00\xffnot http ", 50)
		answer := "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
		var engineGot atomic.Value
		e := newEngine(t, func(c net.Conn) {
			buf := make([]byte, len(garbage))
			n, _ := io.ReadFull(c, buf)
			engineGot.Store(string(buf[:n]))
			_, _ = io.WriteString(c, answer)
		})
		h := newHarness(t, func(c *config) { c.upstreamTCP = e.addr })
		cl := dialRelay(t, h.addr)
		cl.send(garbage[:11])
		time.Sleep(20 * time.Millisecond)
		cl.send(garbage[11:])
		if got := cl.rest(); string(got) != answer {
			t.Fatalf("client got %q", got)
		}
		evs := h.final()
		if engineGot.Load() != garbage {
			t.Fatalf("engine got %q", engineGot.Load())
		}
		u := ofKind(evs, "unparsed")
		if len(u) != 1 || u[0].s("dir") != "req" || u[0].f("c") != 1 || u[0].s("why") == "" {
			t.Fatalf("unparsed %v", u)
		}
		c := ofKind(evs, "close")[0]
		if !reflect.DeepEqual(c["unparsed"], []any{"req"}) || c.f("reqs") != 0 || c.f("up") != float64(len(garbage)) ||
			c.f("down") != float64(len(answer)) || c["mid_response"] != false {
			t.Fatalf("close %v", c)
		}
		if len(ofKind(evs, "req"))+len(ofKind(evs, "drop"))+len(ofKind(evs, "abort")) != 0 {
			t.Fatalf("events %v", kinds(evs))
		}
	})
	t.Run("response", func(t *testing.T) {
		garbage := "\x00\x01garbage\r\n\r\nmore|HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n|tail"
		e := newEngine(t, httpConn(map[string]route{"/g": fixed(garbage, false)}))
		h := newHarness(t, func(c *config) { c.upstreamTCP = e.addr })
		cl := dialRelay(t, h.addr)
		cl.send(get("/g"))
		if got := cl.rest(); string(got) != strings.ReplaceAll(garbage, "|", "") {
			t.Fatalf("client got %q", got)
		}
		evs := h.final()
		u := ofKind(evs, "unparsed")
		if len(u) != 1 || u[0].s("dir") != "resp" {
			t.Fatalf("unparsed %v", u)
		}
		c := ofKind(evs, "close")[0]
		if !reflect.DeepEqual(c["unparsed"], []any{"resp"}) || c["mid_response"] != false || c.s("how") != "down-eof" {
			t.Fatalf("close %v", c)
		}
		if len(ofKind(evs, "req"))+len(ofKind(evs, "drop"))+len(ofKind(evs, "abort")) != 0 {
			t.Fatalf("events %v", kinds(evs))
		}
	})
}

// The real byte path: the PUMP script as a local process instead of inside incus exec.
func TestProcessPump(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	srv := sseEngine(t, nil)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	h := newHarness(t, func(c *config) { c.pumpArgv = []string{py, "-u", "-c", fmt.Sprintf(pumpScript, port)} })
	cl := dialRelay(t, h.addr)
	cl.send(get("/health"))
	cl.response("GET")
	cl.send(post("/v1/chat/completions", chatBody))
	cl.response("POST")
	_ = cl.c.CloseWrite() // stdin closes, the pump half-closes, the engine closes, the pump exits 0
	if extra := cl.rest(); len(extra) != 0 {
		t.Fatalf("extra bytes %q", extra)
	}
	evs := h.final()
	reqs := ofKind(evs, "req")
	if len(reqs) != 2 || reqs[0].s("path") != "/health" || reqs[0].f("status") != 200 {
		t.Fatalf("reqs %v", reqs)
	}
	checkUsage(t, reqs[1])
	if reqs[1].f("t_first_body")-reqs[1].f("t_resp") < 0.15 {
		t.Fatalf("prefill not visible through the pump: %v", reqs[1])
	}
	c := ofKind(evs, "close")[0]
	if c.s("how") != "up-eof" || c.s("side") != "client" || c.f("pump_rc") != 0 || c.isNull("pump_rc") ||
		c.f("up") != float64(cl.sent) || c.f("down") != float64(cl.got) {
		t.Fatalf("close %v", c)
	}
}

// A pump that keeps running after its stdout closed is killed pumpGrace after its stdin closes.
func TestPumpKilledAfterGrace(t *testing.T) {
	h := newHarness(t, func(c *config) { c.pumpArgv = []string{"/bin/sh", "-c", "exec >&-; exec sleep 30"} })
	cl := dialRelay(t, h.addr)
	t0 := time.Now()
	if extra := cl.rest(); len(extra) != 0 {
		t.Fatalf("extra bytes %q", extra)
	}
	if d := time.Since(t0); d > 1500*time.Millisecond {
		t.Fatalf("the client waited %v for the end of a connection whose pump stdout closed", d)
	}
	h.waitFor("close", count("close", 1))
	evs := h.final()
	c := ofKind(evs, "close")[0]
	if c.s("how") != "down-eof" || c.f("pump_rc") != -9 || c.f("dur_s") < pumpGrace.Seconds()-0.1 {
		t.Fatalf("close %v", c)
	}
}

func TestPumpFailed(t *testing.T) {
	for _, mod := range []func(*config, string){
		func(c *config, dir string) { c.pumpArgv = []string{filepath.Join(dir, "no-such-pump")} },
		func(c *config, _ string) { c.upstreamTCP = "127.0.0.1:1" },
	} {
		dir := t.TempDir()
		h := newHarness(t, func(c *config) { mod(c, dir) })
		cl := dialRelay(t, h.addr)
		cl.send(get("/v1/models"))
		_ = cl.c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.ReadAll(cl.br) // EOF, or a reset when the request was still unread
		h.waitFor("close", count("close", 1))
		evs := h.final()
		pe := ofKind(evs, "pump_error")
		if len(pe) != 1 || pe[0].f("c") != 1 || pe[0].s("err") == "" {
			t.Fatalf("pump_error %v", pe)
		}
		c := ofKind(evs, "close")[0]
		if c.s("how") != "pump-failed" || c.s("side") != "server" || !c.isNull("pump_rc") || c["mid_response"] != false {
			t.Fatalf("close %v", c)
		}
	}
}
