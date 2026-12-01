package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// memTracker is a tracker whose log lines are collected in memory.
type memTracker struct {
	*tracker
	log   *eventLog
	mu    sync.Mutex
	lines []map[string]any
	now   epoch
}

func newMemTracker(t *testing.T) *memTracker {
	t.Helper()
	m := &memTracker{now: 1_700_000_000}
	log, err := openEventLog("", func(line []byte) {
		var ev map[string]any
		if err := json.Unmarshal(line, &ev); err != nil {
			t.Errorf("bad log line %q: %v", line, err)
			return
		}
		m.mu.Lock()
		m.lines = append(m.lines, ev)
		m.mu.Unlock()
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.log = log
	m.tracker = newTracker(7, log, nil)
	return m
}

func (m *memTracker) feedStr(d dir, s string) {
	m.now += 0.001
	m.feed(d, []byte(s), m.now)
}

// events closes the log and returns every line, by kind.
func (m *memTracker) events() map[string][]map[string]any {
	m.log.Close()
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]map[string]any{}
	for _, ev := range m.lines {
		k := ev["ev"].(string)
		out[k] = append(out[k], ev)
	}
	return out
}

func chunk(s string) string { return fmt.Sprintf("%x\r\n%s\r\n", len(s), s) }

const sseBody = "data: {\"id\":\"chatcmpl-x1\",\"choices\":[{\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n" +
	"data: {\"id\":\"chatcmpl-x1\",\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"length\"}]}\n\n" +
	"data: {\"id\":\"chatcmpl-x1\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"total_tokens\":12," +
	"\"completion_tokens\":2,\"prompt_tokens_details\":{\"cached_tokens\":0}}}\n\n" +
	"data: [DONE]\n\n"

var (
	splitReqStream = "GET /a HTTP/1.1\r\nHost: x\r\n\r\n" +
		"\r\n" + // a stray empty line between requests is allowed
		"POST /b HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\nExpect: 100-continue\r\n\r\nhello" +
		"POST /c HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n3;x=y\r\nabc\r\n2\r\nde\r\n0\r\nT: 1\r\n\r\n" +
		"HEAD /d HTTP/1.1\r\nHost: x\r\n\r\n" +
		"GET /e HTTP/1.1\r\nHost: x\r\n\r\n" +
		"GET /lf HTTP/1.1\nHost: x\n\n" + // bare LF line ends
		"GET /f?q=1&r=2 HTTP/1.0\r\nHost: x\r\n\r\n"
	splitRespStream = "HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nabcd" +
		"HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 201 Created\r\ncontent-length: 0\r\n\r\n" +
		"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n" +
		chunk(sseBody[:40]) + chunk(sseBody[40:200]) + chunk(sseBody[200:]) + "0\r\nX-Trailer: y\r\n\r\n" +
		"HTTP/1.1 200 OK\r\nContent-Length: 99\r\n\r\n" + // HEAD: no body
		"HTTP/1.1 304 Not Modified\r\nContent-Length: 10\r\n\r\n" + // 304: no body
		"HTTP/1.1 200 OK\nContent-Length: 2\n\nok" + // bare LF line ends
		"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nclose-delimited body" // ends at EOF
)

type wantRec struct {
	method, path      string
	status            float64
	reqBody, respBody float64
	id, finish        string
	sseDone           bool
	usage             map[string]any
}

var splitWant = []wantRec{
	{method: "GET", path: "/a", status: 200, respBody: 4},
	{method: "POST", path: "/b", status: 201, reqBody: 5},
	{method: "POST", path: "/c", status: 200, reqBody: 5, respBody: float64(len(sseBody)), id: "chatcmpl-x1",
		finish: "length", sseDone: true,
		usage: map[string]any{"prompt_tokens": 10.0, "completion_tokens": 2.0, "cached_tokens": 0.0,
			"total_tokens": 12.0}},
	{method: "HEAD", path: "/d", status: 200},
	{method: "GET", path: "/e", status: 304},
	{method: "GET", path: "/lf", status: 200, respBody: 2},
	{method: "GET", path: "/f?q=1&r=2", status: 200, respBody: 20},
}

func checkRecords(t *testing.T, label string, evs map[string][]map[string]any, want []wantRec, cid float64) {
	t.Helper()
	if u := evs["unparsed"]; len(u) > 0 {
		t.Fatalf("%s: unexpected unparsed: %v", label, u)
	}
	got := evs["req"]
	if len(got) != len(want) {
		t.Fatalf("%s: %d req records, want %d: %v", label, len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g["c"] != cid || g["n"] != float64(i+1) || g["method"] != w.method || g["path"] != w.path ||
			g["status"] != w.status || g["req_body"] != w.reqBody || g["resp_body"] != w.respBody ||
			g["complete"] != true {
			t.Fatalf("%s: record %d = %v, want %+v", label, i, g, w)
		}
		if id, _ := g["id"].(string); id != w.id {
			t.Fatalf("%s: record %d id %q, want %q", label, i, id, w.id)
		}
		if fr, _ := g["finish_reason"].(string); fr != w.finish {
			t.Fatalf("%s: record %d finish_reason %q, want %q", label, i, fr, w.finish)
		}
		if done, _ := g["sse_done"].(bool); done != w.sseDone {
			t.Fatalf("%s: record %d sse_done %v", label, i, g["sse_done"])
		}
		if w.usage != nil {
			if fmt.Sprint(g["usage"]) != fmt.Sprint(w.usage) {
				t.Fatalf("%s: record %d usage %v, want %v", label, i, g["usage"], w.usage)
			}
		} else if _, ok := g["usage"]; ok {
			t.Fatalf("%s: record %d has usage %v", label, i, g["usage"])
		}
		ts := func(k string) float64 { f, _ := g[k].(float64); return f }
		if ts("t_start") == 0 || ts("t_sent") < ts("t_start") || ts("t_resp") == 0 || ts("t_end") < ts("t_resp") {
			t.Fatalf("%s: record %d bad times %v", label, i, g)
		}
		if (w.respBody > 0) != (g["t_first_body"] != nil) {
			t.Fatalf("%s: record %d t_first_body %v with resp_body %v", label, i, g["t_first_body"], w.respBody)
		}
	}
}

// Any split of either stream gives the same records.
func TestFramerSplits(t *testing.T) {
	run := func(label string, reqParts, respParts []string) {
		m := newMemTracker(t)
		for _, p := range reqParts {
			m.feedStr(dirReq, p)
		}
		for _, p := range respParts {
			m.feedStr(dirResp, p)
		}
		m.eof(dirResp, m.now+1)
		if m.inFlight() != nil {
			t.Fatalf("%s: request still in flight", label)
		}
		checkRecords(t, label, m.events(), splitWant, 7)
	}
	whole := func(s string) []string { return []string{s} }
	for i := 0; i <= len(splitRespStream); i++ {
		run(fmt.Sprintf("resp split %d", i), whole(splitReqStream),
			[]string{splitRespStream[:i], splitRespStream[i:]})
	}
	for i := 0; i <= len(splitReqStream); i++ {
		run(fmt.Sprintf("req split %d", i), []string{splitReqStream[:i], splitReqStream[i:]},
			whole(splitRespStream))
	}
	bytewise := func(s string) []string { return strings.Split(s, "") }
	run("byte by byte", bytewise(splitReqStream), bytewise(splitRespStream))
}

func TestFramerGarbage(t *testing.T) {
	reqs := map[string]string{
		"tls":            "\x16\x03\x01\x02\x00\x01\x00\x01\xfc\x03\x03",
		"words":          "hello world\r\n\r\n",
		"http2 preface":  "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n",
		"no version":     "GET /\r\n\r\n",
		"long method":    strings.Repeat("A", 40),
		"bad length":     "POST / HTTP/1.1\r\nContent-Length: x\r\n\r\n",
		"bad chunk":      "POST / HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\n",
		"gzip only":      "POST / HTTP/1.1\r\nTransfer-Encoding: gzip\r\n\r\n",
		"head too large": "GET /" + strings.Repeat("a", headLimit+10),
	}
	for name, g := range reqs {
		t.Run("req "+name, func(t *testing.T) {
			m := newMemTracker(t)
			half := len(g) / 2
			m.feedStr(dirReq, g[:half])
			m.feedStr(dirReq, g[half:])
			m.feedStr(dirReq, "GET / HTTP/1.1\r\n\r\nmore garbage after the break")
			evs := m.events()
			if u := evs["unparsed"]; len(u) != 1 || u[0]["dir"] != "req" || u[0]["c"] != 7.0 || u[0]["why"] == "" {
				t.Fatalf("unparsed = %v", u)
			}
			if len(evs["req"]) != 0 {
				t.Fatalf("req records %v", evs["req"])
			}
		})
	}
	resps := map[string]string{
		"binary":           "\x00\x01\x02\x03",
		"http2":            "HTTP/2 200\r\n\r\n",
		"status 2000":      "HTTP/1.1 2000 OK\r\n\r\n",
		"bad chunk size":   "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nxyz\r\n",
		"two lengths":      "HTTP/1.1 200 OK\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n",
		"chunk no CRLF":    "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabcX\r\n",
		"chunk line limit": "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n" + strings.Repeat("0", lineLimit+5),
	}
	for name, g := range resps {
		t.Run("resp "+name, func(t *testing.T) {
			m := newMemTracker(t)
			m.feedStr(dirReq, "GET /x HTTP/1.1\r\nHost: x\r\n\r\n")
			half := len(g) / 2
			m.feedStr(dirResp, g[:half])
			m.feedStr(dirResp, g[half:])
			m.feedStr(dirResp, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
			m.eof(dirResp, m.now+1)
			if m.inFlight() != nil {
				t.Fatal("a request with its response direction unparsed is not reported in flight")
			}
			evs := m.events()
			if u := evs["unparsed"]; len(u) != 1 || u[0]["dir"] != "resp" {
				t.Fatalf("unparsed = %v", u)
			}
			if len(evs["req"]) != 0 {
				t.Fatalf("req records %v", evs["req"])
			}
		})
	}
}

// A request line that broke after its head parsed is still a request: it stays pending for its response.
func TestFramerBrokenBodyKeepsRequest(t *testing.T) {
	m := newMemTracker(t)
	m.feedStr(dirReq, "POST /p HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\nnot-hex\r\n")
	m.feedStr(dirResp, "HTTP/1.1 400 Bad Request\r\nContent-Length: 3\r\n\r\nbad")
	evs := m.events()
	if len(evs["unparsed"]) != 1 || len(evs["req"]) != 1 || evs["req"][0]["status"] != 400.0 ||
		evs["req"][0]["t_sent"] != nil {
		t.Fatalf("events %v", evs)
	}
}

func TestFramerTunnel(t *testing.T) {
	m := newMemTracker(t)
	m.feedStr(dirReq, "GET /ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	m.feedStr(dirResp, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n\x81\x05hello")
	m.feedStr(dirReq, "\x81\x85\x00\x00\x00\x00hello")
	m.feedStr(dirResp, "\x00\xff binary")
	evs := m.events()
	if len(evs["unparsed"]) != 0 || len(evs["req"]) != 1 || evs["req"][0]["status"] != 101.0 {
		t.Fatalf("events %v", evs)
	}
}

func TestRecordScanWindows(t *testing.T) {
	m := newMemTracker(t)
	m.feedStr(dirReq, "POST /v1/chat/completions HTTP/1.1\r\nContent-Length: 0\r\n\r\n")
	pad := strings.Repeat("x", bodyHeadKeep)
	body := pad + `"id":"too-late"` + // after the first 1 KiB: not the id
		`"usage":{"prompt_tokens":1,"completion_tokens":1}` + strings.Repeat("y", 2*bodyTailKeep) + // outside the tail
		`"finish_reason":"stop","usage":{"prompt_tokens":5,"prompt_tokens":6,"total_tokens":9}` +
		`"finish_reason":"tool_calls"`
	m.feedStr(dirResp, fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", len(body)))
	// Feed in pieces of different sizes, one of them larger than the tail window.
	for i, step := 0, 1; i < len(body); step = step*3 + 1 {
		j := min(len(body), i+step)
		m.feedStr(dirResp, body[i:j])
		i = j
	}
	evs := m.events()
	r := evs["req"][0]
	if _, ok := r["id"]; ok {
		t.Fatalf("id found past the first 1 KiB: %v", r["id"])
	}
	if fmt.Sprint(r["usage"]) != "map[prompt_tokens:6 total_tokens:9]" {
		t.Fatalf("usage %v", r["usage"])
	}
	if r["finish_reason"] != "tool_calls" {
		t.Fatalf("finish_reason %v", r["finish_reason"])
	}
	if _, ok := r["sse_done"]; ok {
		t.Fatal("sse_done without [DONE]")
	}
}

func TestEncodeEvent(t *testing.T) {
	line := string(encodeEvent("req", mustTime(t, 1764345600.123456), reqEv{C: 3, reqRecord: reqRecord{N: 1,
		Path: strOrNull("/a?b=1&c=<d>")}}))
	want := `{"ev":"req","t":1764345600.1235,"c":3,"n":1,"method":null,"path":"/a?b=1&c=<d>","status":null,` +
		`"t_start":null,"t_sent":null,"t_resp":null,"t_first_body":null,"t_end":null,"req_body":0,"resp_body":0,` +
		`"complete":false}` + "\n"
	if line != want {
		t.Fatalf("got  %s\nwant %s", line, want)
	}
	if got := string(encodeEvent("relay_stop", mustTime(t, 2), nil)); got != `{"ev":"relay_stop","t":2.0000}`+"\n" {
		t.Fatalf("got %s", got)
	}
}

func TestCapturesSentSamplingFromModelRequest(t *testing.T) {
	m := newMemTracker(t)
	// Test a large (> bodyHeadKeep+bodyTailKeep) request with an unescaped nested object
	// {"temperature":0.1,"max_tokens":99} inside messages[] AND a trailing "stop":["END"] array
	// after top-level max_tokens/reasoning_effort.
	pad := strings.Repeat("x", 9000)
	reqBody := `{"model":"thinkingmachines/Inkling-2-Mini","stream":true,"messages":[{"role":"user","meta":{"temperature":0.1,"max_tokens":99},"content":"` + pad + `"}],"max_tokens":65536,"reasoning_effort":"high","stop":["END"]}`
	m.feedStr(dirReq, fmt.Sprintf("POST /v1/chat/completions HTTP/1.1\r\nContent-Length: %d\r\n\r\n%s", len(reqBody), reqBody))
	respBody := `{"id":"chatcmpl-1","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`
	m.feedStr(dirResp, fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(respBody), respBody))
	evs := m.events()
	if len(evs["req"]) != 1 {
		t.Fatalf("expected 1 req event, got %d", len(evs["req"]))
	}
	ss, ok := evs["req"][0]["sent_sampling"].(map[string]any)
	if !ok {
		t.Fatalf("missing sent_sampling in req event: %v", evs["req"][0])
	}
	if ss["max_tokens"] != 65536.0 {
		t.Errorf("max_tokens = %v, want 65536", ss["max_tokens"])
	}
	if ss["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort = %v, want high", ss["reasoning_effort"])
	}
	if _, leaked := ss["temperature"]; leaked {
		t.Errorf("nested object leaked into sent_sampling.temperature: %v", ss["temperature"])
	}
}
