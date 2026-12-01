package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/record"

	"automagik.si/lmark/internal/telemetry"
)

// HTTP/1.x framing of one connection, both directions. It only observes: the pumps hand it each chunk before
// writing it on, and nothing it does can stop or change a byte. A direction it cannot parse is marked unparsed
// once and ignored from then on; the bytes keep flowing and only the byte counts remain for it.

type dir int

const (
	dirReq  dir = iota // client -> engine
	dirResp            // engine -> client
)

func (d dir) String() string {
	if d == dirReq {
		return "req"
	}
	return "resp"
}

const (
	headLimit    = 64 << 10 // a message head larger than this is a parse error
	lineLimit    = 8 << 10  // chunk-size and trailer lines
	bodyHeadKeep = 1024     // response body prefix kept for the id
	bodyTailKeep = 4096     // response body suffix kept for usage, finish_reason, [DONE]
	pathKeep     = 2048     // request targets longer than this are cut in the log
)

var (
	idRE     = regexp.MustCompile(`"id"\s*:\s*"([^"]{1,120})"`)
	finishRE = regexp.MustCompile(`"finish_reason"\s*:\s*"([a-z_]{1,40})"`)
	maxTokRE = regexp.MustCompile(`"(?:max_tokens|max_completion_tokens)"\s*:\s*(\d{1,12})`)
	tempRE   = regexp.MustCompile(`"temperature"\s*:\s*(-?\d+(?:\.\d+)?)`)
	topPRE   = regexp.MustCompile(`"top_p"\s*:\s*(-?\d+(?:\.\d+)?)`)
	topKRE   = regexp.MustCompile(`"top_k"\s*:\s*(-?\d+(?:\.\d+)?)`)
	minPRE   = regexp.MustCompile(`"min_p"\s*:\s*(-?\d+(?:\.\d+)?)`)
	effortRE = regexp.MustCompile(`"reasoning_effort"\s*:\s*(?:"([^"]{1,32})"|(\d+(?:\.\d+)?))`)
	usageREs = func() (m [5]*regexp.Regexp) {
		for i, k := range usageKeys {
			m[i] = regexp.MustCompile(`"` + k + `"\s*:\s*(\d{1,15})`)
		}
		return m
	}()
)

var usageKeys = [5]string{"prompt_tokens", "completion_tokens", "cached_tokens", "reasoning_tokens", "total_tokens"}

type sentSampling struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	TopP            *float64 `json:"top_p,omitempty"`
	TopK            *float64 `json:"top_k,omitempty"`
	MinP            *float64 `json:"min_p,omitempty"`
	MaxTokens       *int64   `json:"max_tokens,omitempty"`
	ReasoningEffort string   `json:"reasoning_effort,omitempty"`
}

// request is one HTTP request and its response.
type request struct {
	n                                 int
	method, path                      string
	status                            int
	tStart, tSent, tResp, tBody, tEnd epoch
	reqBody, respBody                 int64
	reqHead, reqTail                  []byte // request body head/tail kept for top-level sampling params
	head, tail                        []byte // response body: first bodyHeadKeep bytes, last bodyTailKeep..2x bytes
	done                              bool
	auditModel                        bool
	capture                           *capturedRequest
}

type usage struct {
	PromptTokens     *int64 `json:"prompt_tokens,omitempty"`
	CompletionTokens *int64 `json:"completion_tokens,omitempty"`
	CachedTokens     *int64 `json:"cached_tokens,omitempty"`
	ReasoningTokens  *int64 `json:"reasoning_tokens,omitempty"`
	TotalTokens      *int64 `json:"total_tokens,omitempty"`
}

type reqRecord struct {
	N              int           `json:"n"`
	Method         *string       `json:"method"`
	Path           *string       `json:"path"`
	Status         *int          `json:"status"`
	TStart         epoch         `json:"t_start"`
	TSent          epoch         `json:"t_sent"`
	TResp          epoch         `json:"t_resp"`
	TFirstBody     epoch         `json:"t_first_body"`
	TEnd           epoch         `json:"t_end"`
	ReqBody        int64         `json:"req_body"`
	RespBody       int64         `json:"resp_body"`
	Complete       bool          `json:"complete"`
	ID             string        `json:"id,omitempty"`
	AnsweringModel string        `json:"answering_model,omitempty"`
	SentSampling   *sentSampling `json:"sent_sampling,omitempty"`
	Usage          *usage        `json:"usage,omitempty"`
	FinishReason   string        `json:"finish_reason,omitempty"`
	SSEDone        bool          `json:"sse_done,omitempty"`
}

// topLevelTailSlice returns the suffix of a (possibly head-truncated) JSON object
// starting after any unmatched '[' or '{' from the truncated interior, stripping
// nested [...] and {...} values so only root-level scalar fields remain.
func topLevelTailSlice(t []byte) []byte {
	end := bytes.LastIndexByte(t, '}')
	if end <= 0 {
		return nil
	}
	// Walk backwards from before the closing '}' keeping bytes at root object depth (0).
	// Stop as soon as depth drops below 0 (entering an unmatched truncated container).
	depth := 0
	inStr := false
	rev := make([]byte, 0, end)
	for i := end - 1; i >= 0; i-- {
		c := t[i]
		if inStr {
			if c == '"' {
				bs := 0
				for j := i - 1; j >= 0 && t[j] == '\\'; j-- {
					bs++
				}
				if bs%2 == 0 {
					inStr = false
				}
			}
			if depth == 0 {
				rev = append(rev, c)
			}
			continue
		}
		if c == '"' {
			inStr = true
			if depth == 0 {
				rev = append(rev, c)
			}
			continue
		}
		if c == ']' || c == '}' {
			depth++
			continue
		}
		if c == '[' || c == '{' {
			if depth == 0 {
				break
			}
			depth--
			continue
		}
		if depth == 0 {
			rev = append(rev, c)
		}
	}
	for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
		rev[l], rev[r] = rev[r], rev[l]
	}
	return rev
}

func extractSentSampling(head, tail []byte) *sentSampling {
	if len(head) == 0 && len(tail) == 0 {
		return nil
	}
	// Fast path: when head is the complete JSON object, unmarshal top-level keys directly.
	var top map[string]json.RawMessage
	if len(head) > 0 && json.Unmarshal(head, &top) == nil && top != nil {
		var s sentSampling
		found := false
		readFloat := func(key string) *float64 {
			raw, ok := top[key]
			if !ok {
				return nil
			}
			var v float64
			if json.Unmarshal(raw, &v) == nil {
				found = true
				return &v
			}
			return nil
		}
		s.Temperature = readFloat("temperature")
		s.TopP = readFloat("top_p")
		s.TopK = readFloat("top_k")
		s.MinP = readFloat("min_p")
		if raw, ok := top["max_tokens"]; ok {
			var v int64
			if json.Unmarshal(raw, &v) == nil {
				s.MaxTokens = &v
				found = true
			}
		}
		if raw, ok := top["reasoning_effort"]; ok {
			var sv string
			if json.Unmarshal(raw, &sv) == nil && sv != "" {
				s.ReasoningEffort = sv
				found = true
			} else {
				var fv float64
				if json.Unmarshal(raw, &fv) == nil {
					s.ReasoningEffort = strconv.FormatFloat(fv, 'f', -1, 64)
					found = true
				}
			}
		}
		if !found {
			return nil
		}
		return &s
	}

	// Truncated large request: scan top-level head before "messages"/"tools"/"prompt",
	// plus root-level scalar fields in tail (ignoring nested arrays/objects like "stop":[...]).
	h := head
	for _, marker := range [][]byte{[]byte(`"messages"`), []byte(`"tools"`), []byte(`"prompt"`)} {
		if idx := bytes.Index(h, marker); idx >= 0 {
			h = h[:idx]
		}
	}
	t := tail
	if len(t) > bodyTailKeep {
		t = t[len(t)-bodyTailKeep:]
	}
	t = topLevelTailSlice(t)
	var buf []byte
	buf = append(buf, h...)
	buf = append(buf, ' ')
	buf = append(buf, t...)

	var s sentSampling
	found := false
	parseFloat := func(re *regexp.Regexp) *float64 {
		ms := re.FindAllSubmatch(buf, -1)
		if len(ms) == 0 {
			return nil
		}
		v, err := strconv.ParseFloat(string(ms[len(ms)-1][1]), 64)
		if err != nil {
			return nil
		}
		found = true
		return &v
	}
	s.Temperature = parseFloat(tempRE)
	s.TopP = parseFloat(topPRE)
	s.TopK = parseFloat(topKRE)
	s.MinP = parseFloat(minPRE)
	if ms := maxTokRE.FindAllSubmatch(buf, -1); len(ms) > 0 {
		if v, err := strconv.ParseInt(string(ms[len(ms)-1][1]), 10, 64); err == nil {
			s.MaxTokens = &v
			found = true
		}
	}
	if ms := effortRE.FindAllSubmatch(buf, -1); len(ms) > 0 {
		last := ms[len(ms)-1]
		if len(last[1]) > 0 {
			s.ReasoningEffort = string(last[1])
			found = true
		} else if len(last[2]) > 0 {
			s.ReasoningEffort = string(last[2])
			found = true
		}
	}
	if !found {
		return nil
	}
	return &s
}

func strOrNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *request) record() reqRecord {
	rec := reqRecord{N: r.n, Method: strOrNull(r.method), Path: strOrNull(r.path), TStart: r.tStart,
		TSent: r.tSent, TResp: r.tResp, TFirstBody: r.tBody, TEnd: r.tEnd, ReqBody: r.reqBody,
		RespBody: r.respBody, Complete: r.done}
	if r.status != 0 {
		st := r.status
		rec.Status = &st
	}
	if r.auditModel && r.status/100 == 2 && r.done {
		rec.AnsweringModel = answeringModel(r.head, r.respBody)
	}
	if r.method == "POST" && modelPath(r.path) {
		rec.SentSampling = extractSentSampling(r.reqHead, r.reqTail)
	}
	if m := idRE.FindSubmatch(r.head); m != nil {
		rec.ID = string(m[1])
	}
	tail := r.tail
	if len(tail) > bodyTailKeep {
		tail = tail[len(tail)-bodyTailKeep:]
	}
	var u usage
	dst := [5]**int64{&u.PromptTokens, &u.CompletionTokens, &u.CachedTokens, &u.ReasoningTokens, &u.TotalTokens}
	found := false
	for i, re := range usageREs {
		ms := re.FindAllSubmatch(tail, -1)
		if len(ms) == 0 {
			continue
		}
		v, err := strconv.ParseInt(string(ms[len(ms)-1][1]), 10, 64)
		if err != nil {
			continue
		}
		*dst[i] = &v
		found = true
	}
	if found {
		rec.Usage = &u
	}
	if ms := finishRE.FindAllSubmatch(tail, -1); len(ms) > 0 {
		rec.FinishReason = string(ms[len(ms)-1][1])
	}
	if bytes.Contains(tail, []byte("[DONE]")) {
		rec.SSEDone = true
	}
	return rec
}

// tracker pairs the requests of one connection with their responses (HTTP/1.1 answers in order) and logs a req
// record when a response completes. The caller serializes every call (conn.mu).
type tracker struct {
	cid   int
	log   *eventLog
	stats *telemetry.RelayStatsWriter

	reqF, respF framer

	reqs           int        // requests started on this connection
	pending        []*request // requests whose response is not complete, oldest first
	uploading      *request   // request whose head or body is being read from the client
	unparsed       []string   // directions marked unparsed, in order
	respUnparsed   bool
	auditModels    bool
	capture        *capture
	captureSession string
	captured       map[int]*request
}

func newTracker(cid int, log *eventLog, stats *telemetry.RelayStatsWriter) *tracker {
	t := &tracker{cid: cid, log: log, stats: stats}
	t.reqF = framer{t: t, d: dirReq}
	t.respF = framer{t: t, d: dirResp}
	return t
}

func (t *tracker) framer(d dir) *framer {
	if d == dirReq {
		return &t.reqF
	}
	return &t.respF
}

func (t *tracker) feed(d dir, data []byte, now epoch) { t.framer(d).feed(data, now) }
func (t *tracker) eof(d dir, now epoch)               { t.framer(d).eof(now) }

func (t *tracker) target() *request {
	if len(t.pending) == 0 {
		return nil
	}
	return t.pending[0]
}

// inFlight is the oldest request whose response is not complete, or nil. With the response direction unparsed it
// is nil: whether a response completed is then unknown, and the relay does not claim a drop it cannot see.
func (t *tracker) inFlight() *request {
	if t.respUnparsed {
		return nil
	}
	return t.target()
}

func (t *tracker) start(d dir, now epoch) {
	if d == dirReq {
		t.reqs++
		r := &request{n: t.reqs, tStart: now}
		t.uploading = r
		t.pending = append(t.pending, r)
		t.captureOpen(r, now)
		return
	}
	if r := t.target(); r != nil && r.tResp == 0 {
		r.tResp = now
	}
}

type framingKind int

const (
	frNone    framingKind = iota // no body: the message is complete
	frLength                     // content-length body
	frChunked                    // chunked body
	frClose                      // body ends when the connection closes
	frInterim                    // 1xx: the final response head follows
	frTunnel                     // 101 or CONNECT 2xx: the connection stops being HTTP
)

type framing struct {
	kind framingKind
	n    int64
}

func (t *tracker) head(d dir, h parsedHead) (framing, error) {
	if d == dirReq {
		if r := t.uploading; r != nil {
			if r.capture != nil {
				r.capture.requestHead = h.meta
				r.capture.target = h.target
			}
			r.method = h.method
			r.path = h.target
			if r.capture != nil {
				r.path = capturePath(r.path)
			}
			if len(r.path) > pathKeep {
				r.path = r.path[:pathKeep]
			}
		}
		if h.te != "" {
			if h.chunked {
				return framing{kind: frChunked}, nil
			}
			return framing{}, fmt.Errorf("request transfer-encoding %q", h.te)
		}
		if h.cl > 0 {
			return framing{kind: frLength, n: h.cl}, nil
		}
		return framing{kind: frNone}, nil
	}
	r := t.target()
	st := h.status
	if st == 101 {
		if r != nil {
			r.status = st
		}
		return framing{kind: frTunnel}, nil
	}
	if st >= 100 && st < 200 {
		return framing{kind: frInterim}, nil
	}
	if r == nil {
		t.gap("orphan_response", time.Now())
	}
	if r != nil {
		r.status = st
		if r.capture != nil {
			r.capture.responseHead = h.meta
		}
		if r.method == "CONNECT" && st/100 == 2 {
			return framing{kind: frTunnel}, nil
		}
	}
	if (r != nil && r.method == "HEAD") || st == 204 || st == 304 {
		return framing{kind: frNone}, nil
	}
	if h.te != "" {
		if h.chunked {
			return framing{kind: frChunked}, nil
		}
		return framing{kind: frClose}, nil
	}
	if h.cl >= 0 {
		if h.cl == 0 {
			return framing{kind: frNone}, nil
		}
		return framing{kind: frLength, n: h.cl}, nil
	}
	return framing{kind: frClose}, nil
}

func (t *tracker) body(d dir, b []byte, now epoch) {
	if len(b) == 0 {
		return
	}
	if d == dirReq {
		if r := t.uploading; r != nil {
			r.reqBody += int64(len(b))
			if c := r.capture; c != nil {
				c.request.Write(b)
			}
			if r.method == "POST" && modelPath(r.path) {
				if room := bodyHeadKeep - len(r.reqHead); room > 0 {
					r.reqHead = append(r.reqHead, b[:min(room, len(b))]...)
				}
				if len(b) >= bodyTailKeep {
					r.reqTail = append(r.reqTail[:0], b[len(b)-bodyTailKeep:]...)
				} else {
					r.reqTail = append(r.reqTail, b...)
					if len(r.reqTail) > 2*bodyTailKeep {
						n := copy(r.reqTail, r.reqTail[len(r.reqTail)-bodyTailKeep:])
						r.reqTail = r.reqTail[:n]
					}
				}
			}
		}
		return
	}
	r := t.target()
	if r == nil {
		return
	}
	if r.tBody == 0 {
		r.tBody = now
	}
	r.respBody += int64(len(b))
	if r.capture != nil {
		r.capture.response.Write(b)
	}
	limit := bodyHeadKeep
	if t.auditModels && r.method == "POST" && modelPath(r.path) {
		r.auditModel = true
		limit = 16 << 10
	}
	if room := limit - len(r.head); room > 0 {
		r.head = append(r.head, b[:min(room, len(b))]...)
	}
	if len(b) >= bodyTailKeep {
		r.tail = append(r.tail[:0], b[len(b)-bodyTailKeep:]...)
	} else {
		r.tail = append(r.tail, b...)
		if len(r.tail) > 2*bodyTailKeep {
			n := copy(r.tail, r.tail[len(r.tail)-bodyTailKeep:])
			r.tail = r.tail[:n]
		}
	}
}

func (t *tracker) done(d dir, now epoch) {
	if d == dirReq {
		if t.uploading != nil {
			t.uploading.tSent = now
			if c := t.uploading.capture; c != nil {
				c.sent = true
				t.captureTerminal(t.uploading, now, "")
			}
		}
		t.uploading = nil
		return
	}
	r := t.target()
	if r == nil {
		return
	}
	r.tEnd = now
	r.done = true
	if r.capture != nil {
		r.capture.answered = true
		t.captureTerminal(r, now, "")
	}
	t.pending[0] = nil
	t.pending = t.pending[1:]
	t.stats.Add(telemetry.StatReqsTotal, 1)
	t.log.emit("req", reqEv{C: t.cid, reqRecord: r.record()})
}

// tunnel: after a 101 (or a CONNECT 2xx) neither direction is HTTP any more. Not an error.
func (t *tracker) tunnel() {
	t.gap("unsupported_tunnel", time.Now())
	t.reqF.state = stTunnel
	t.respF.state = stTunnel
	t.uploading = nil
}

func (t *tracker) broken(d dir, why string) {
	t.unparsed = append(t.unparsed, d.String())
	t.gap("unparsed_"+d.String(), time.Now())
	if d == dirReq {
		// Bytes whose head never parsed were not a request: forget the record their first byte opened.
		if r := t.uploading; r != nil && r.method == "" {
			if n := len(t.pending); n > 0 && t.pending[n-1] == r {
				t.pending[n-1] = nil
				t.pending = t.pending[:n-1]
				t.reqs--
			}
		}
		t.uploading = nil
	} else {
		t.respUnparsed = true
	}
	if t.capture != nil {
		why = "HTTP framing failed"
	}
	t.log.emit("unparsed", unparsedEv{C: t.cid, Dir: d.String(), Why: why})
}

type fstate uint8

const (
	stHead fstate = iota
	stLen
	stChunkSize
	stChunkData
	stChunkCR
	stChunkLF
	stTrailer
	stClose
	stTunnel
)

// framer splits one direction of an HTTP/1.x stream into messages, incrementally: any split of the stream into
// chunks gives the same callbacks.
type framer struct {
	t         *tracker
	d         dir
	state     fstate
	buf       []byte // partial head or chunk line
	remaining int64  // body or chunk bytes left
	inMsg     bool   // a message has started (its first byte was seen)
	lineOK    bool   // the start line of the current head was checked
	broken    bool
}

func (f *framer) feed(data []byte, now epoch) {
	if f.broken || f.state == stTunnel || len(data) == 0 {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			f.fail(fmt.Sprint("internal: ", p))
		}
	}()
	if err := f.parse(data, now); err != nil {
		f.fail(err.Error())
	}
}

func (f *framer) fail(why string) {
	if f.broken {
		return
	}
	f.broken = true
	f.buf = nil
	if len(why) > 160 {
		why = why[:160]
	}
	f.t.broken(f.d, why)
}

// eof: the stream ended. A body framed by the connection closing completes here.
func (f *framer) eof(now epoch) {
	if !f.broken && f.state == stHead && f.inMsg && len(f.buf) > 0 {
		f.t.gap("incomplete_"+f.d.String()+"_head", observed(now))
	}
	if !f.broken && f.state == stClose {
		f.done(now)
	}
}

func (f *framer) done(now epoch) {
	f.state = stHead
	f.inMsg = false
	f.lineOK = false
	if cap(f.buf) > 16<<10 {
		f.buf = nil
	}
	f.t.done(f.d, now)
}

func (f *framer) parse(data []byte, now epoch) error {
	for len(data) > 0 {
		switch f.state {
		case stHead:
			if !f.inMsg {
				if f.d == dirReq && len(f.buf) == 0 {
					// RFC 9112 section 2.2: a server ignores empty lines before a request line.
					i := 0
					for i < len(data) && (data[i] == '\r' || data[i] == '\n') {
						i++
					}
					if data = data[i:]; len(data) == 0 {
						return nil
					}
				}
				f.inMsg = true
				f.t.start(f.d, now)
			}
			var head []byte
			if len(f.buf) == 0 {
				hl, end := headEnd(data, 0)
				if end < 0 {
					f.buf = append(f.buf, data...)
					return f.checkPartial()
				}
				head, data = data[:hl], data[end:]
			} else {
				old := len(f.buf)
				f.buf = append(f.buf, data...)
				// Every '\n' before old-2 was already checked with its two following bytes in view.
				hl, end := headEnd(f.buf, max(0, old-2))
				if end < 0 {
					return f.checkPartial()
				}
				head = f.buf[:hl]
				data = data[end-old:] // end > old: the blank line was not complete in the old buffer
			}
			if len(head) > headLimit {
				return errors.New("head too large")
			}
			h, err := parseHead(f.d, head, f.t.capture != nil)
			f.buf = f.buf[:0]
			f.lineOK = false
			if err != nil {
				return err
			}
			if f.t.capture != nil && h.te != "" {
				if !strings.EqualFold(strings.TrimSpace(h.te), "chunked") {
					f.t.gap("unsupported_transfer_coding", observed(now))
				} else if h.cl >= 0 {
					f.t.gap("ambiguous_transfer_framing", observed(now))
				}
			}
			fr, err := f.t.head(f.d, h)
			if err != nil {
				return err
			}
			switch fr.kind {
			case frNone:
				f.done(now)
			case frInterim:
				// stay in stHead with inMsg set: the final head belongs to the same response
			case frChunked:
				f.state = stChunkSize
			case frClose:
				f.state = stClose
			case frLength:
				f.remaining = fr.n
				f.state = stLen
			case frTunnel:
				f.done(now)
				f.t.tunnel()
				return nil
			}
		case stLen, stChunkData:
			n := min(int64(len(data)), f.remaining)
			f.t.body(f.d, data[:n], now)
			data = data[n:]
			f.remaining -= n
			if f.remaining == 0 {
				if f.state == stLen {
					f.done(now)
				} else {
					f.state = stChunkCR
				}
			}
		case stChunkCR:
			switch data[0] {
			case '\r':
				f.state = stChunkLF
			case '\n':
				f.state = stChunkSize
			default:
				return errors.New("no CRLF after chunk data")
			}
			data = data[1:]
		case stChunkLF:
			if data[0] != '\n' {
				return errors.New("no CRLF after chunk data")
			}
			data = data[1:]
			f.state = stChunkSize
		case stChunkSize, stTrailer:
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				f.buf = append(f.buf, data...)
				if len(f.buf) > lineLimit {
					return errors.New("chunk line too long")
				}
				return nil
			}
			line := data[:i]
			if len(f.buf) > 0 {
				f.buf = append(f.buf, line...)
				line = f.buf
			}
			data = data[i+1:]
			if len(line) > lineLimit {
				return errors.New("chunk line too long")
			}
			line = bytes.TrimRight(line, "\r")
			if f.state == stTrailer {
				f.buf = f.buf[:0]
				if len(bytes.TrimSpace(line)) == 0 {
					f.done(now)
				}
				continue
			}
			size, err := parseChunkSize(line)
			f.buf = f.buf[:0]
			if err != nil {
				return err
			}
			if size == 0 {
				f.state = stTrailer
			} else {
				f.remaining = size
				f.state = stChunkData
			}
		case stClose:
			f.t.body(f.d, data, now)
			return nil
		case stTunnel:
			return nil
		default:
			return fmt.Errorf("bad state %d", f.state)
		}
	}
	return nil
}

// headEnd finds the blank line that ends a message head, searching from index from: "\n\r\n" (a CRLF head ends
// in "\r\n\r\n") or "\n\n" (bare LF line ends, which RFC 9112 section 2.2 lets a recipient accept). It returns the
// head length (up to the '\n' of the last head line, exclusive) and the index just after the blank line, or -1, -1.
func headEnd(b []byte, from int) (headLen, end int) {
	for i := from; i < len(b); i++ {
		j := bytes.IndexByte(b[i:], '\n')
		if j < 0 {
			break
		}
		i += j
		if i+1 < len(b) && b[i+1] == '\n' {
			return i, i + 2
		}
		if i+2 < len(b) && b[i+1] == '\r' && b[i+2] == '\n' {
			return i, i + 3
		}
	}
	return -1, -1
}

// checkPartial rejects a partial head early when what is there already cannot start an HTTP/1.x message, so a
// stream of garbage is marked unparsed at once instead of after 64 KiB.
func (f *framer) checkPartial() error {
	if len(f.buf) > headLimit {
		return errors.New("head too large")
	}
	if f.lineOK {
		return nil
	}
	if i := bytes.IndexByte(f.buf, '\n'); i >= 0 {
		if _, err := parseStartLine(f.d, bytes.TrimRight(f.buf[:i], "\r")); err != nil {
			return err
		}
		f.lineOK = true
		return nil
	}
	return checkStartPrefix(f.d, f.buf)
}

func isTchar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return bytes.IndexByte([]byte("!#$%&'*+-.^_`|~"), c) >= 0
}

const maxMethod = 32

func checkStartPrefix(d dir, b []byte) error {
	if d == dirResp {
		const p = "HTTP/1."
		n := min(len(b), len(p))
		if string(b[:n]) != p[:n] {
			return errors.New("not an HTTP/1.x status line")
		}
		return nil
	}
	for i, c := range b {
		if c == ' ' {
			if i == 0 {
				return errors.New("empty method")
			}
			return nil
		}
		if !isTchar(c) || i >= maxMethod {
			return errors.New("not an HTTP/1.x request line")
		}
	}
	return nil
}

type startLine struct {
	method, target string
	status         int
}

func parseStartLine(d dir, line []byte) (startLine, error) {
	var sl startLine
	if d == dirResp {
		// HTTP/1.x SP 3DIGIT [SP reason]
		if len(line) < 12 || string(line[:7]) != "HTTP/1." || line[7] < '0' || line[7] > '9' || line[8] != ' ' {
			return sl, errors.New("bad status line")
		}
		code := line[9:12]
		for _, c := range code {
			if c < '0' || c > '9' {
				return sl, errors.New("bad status code")
			}
		}
		if len(line) > 12 && line[12] != ' ' {
			return sl, errors.New("bad status line")
		}
		sl.status = int(code[0]-'0')*100 + int(code[1]-'0')*10 + int(code[2]-'0')
		if sl.status < 100 {
			return sl, errors.New("bad status code")
		}
		return sl, nil
	}
	// method SP target SP HTTP/1.x
	parts := bytes.Split(line, []byte(" "))
	if len(parts) != 3 || len(parts[0]) == 0 || len(parts[0]) > maxMethod || len(parts[1]) == 0 {
		return sl, errors.New("bad request line")
	}
	for _, c := range parts[0] {
		if !isTchar(c) {
			return sl, errors.New("bad method")
		}
	}
	v := parts[2]
	if len(v) != 8 || string(v[:7]) != "HTTP/1." || v[7] < '0' || v[7] > '9' {
		return sl, errors.New("not HTTP/1.x")
	}
	sl.method, sl.target = string(parts[0]), string(parts[1])
	return sl, nil
}

type parsedHead struct {
	startLine
	cl      int64  // content-length, -1 when absent
	te      string // transfer-encoding, "" when absent
	meta    record.HTTPMeta
	chunked bool // the final transfer coding is chunked
}

// parseHead parses a message head (without the blank line). The start line is checked strictly; header lines
// are read leniently, since only content-length and transfer-encoding matter here.
func parseHead(d dir, head []byte, capture ...bool) (parsedHead, error) {
	h := parsedHead{cl: -1}
	first, rest, _ := bytes.Cut(head, []byte("\n"))
	sl, err := parseStartLine(d, bytes.TrimRight(first, "\r"))
	if err != nil {
		return h, err
	}
	h.startLine = sl
	var te []byte
	for len(rest) > 0 {
		var ln []byte
		ln, rest, _ = bytes.Cut(rest, []byte("\n"))
		ln = bytes.TrimRight(ln, "\r")
		if len(ln) == 0 || ln[0] == ' ' || ln[0] == '\t' {
			continue // obs-fold or stray empty line
		}
		name, value, ok := bytes.Cut(ln, []byte(":"))
		if !ok {
			continue
		}
		name = bytes.TrimSpace(name)
		value = bytes.TrimSpace(value)
		switch {
		case len(capture) > 0 && capture[0] && bytes.EqualFold(name, []byte("content-type")):
			h.meta.ContentType = joinHeader(h.meta.ContentType, string(value))
		case len(capture) > 0 && capture[0] && bytes.EqualFold(name, []byte("content-encoding")):
			h.meta.ContentEncoding = joinHeader(h.meta.ContentEncoding, string(value))
		case bytes.EqualFold(name, []byte("content-length")):
			n, err := parseContentLength(value)
			if err != nil {
				return h, err
			}
			if h.cl >= 0 && h.cl != n {
				return h, errors.New("conflicting content-length")
			}
			h.cl = n
		case bytes.EqualFold(name, []byte("transfer-encoding")):
			if len(te) > 0 {
				te = append(te, ',')
			}
			te = append(te, value...)
		}
	}
	if len(te) > 0 {
		h.te = string(te)
		codings := bytes.Split(te, []byte(","))
		last := bytes.TrimSpace(codings[len(codings)-1])
		h.chunked = bytes.EqualFold(last, []byte("chunked"))
	}
	return h, nil
}

func joinHeader(previous, value string) string {
	if previous == "" {
		return value
	}
	return previous + ", " + value
}

func parseContentLength(v []byte) (int64, error) {
	// A list of identical values ("5, 5") is allowed by RFC 9110 section 8.6.
	var n int64 = -1
	for _, p := range bytes.Split(v, []byte(",")) {
		p = bytes.TrimSpace(p)
		if len(p) == 0 || len(p) > 18 {
			return 0, errors.New("bad content-length")
		}
		var x int64
		for _, c := range p {
			if c < '0' || c > '9' {
				return 0, errors.New("bad content-length")
			}
			x = x*10 + int64(c-'0')
		}
		if n >= 0 && x != n {
			return 0, errors.New("conflicting content-length")
		}
		n = x
	}
	if n < 0 {
		return 0, errors.New("bad content-length")
	}
	return n, nil
}

func parseChunkSize(line []byte) (int64, error) {
	if i := bytes.IndexByte(line, ';'); i >= 0 {
		line = line[:i]
	}
	line = bytes.Trim(line, " \t")
	if len(line) == 0 || len(line) > 15 {
		return 0, errors.New("bad chunk size")
	}
	var n int64
	for _, c := range line {
		var v byte
		switch {
		case c >= '0' && c <= '9':
			v = c - '0'
		case c >= 'a' && c <= 'f':
			v = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			v = c - 'A' + 10
		default:
			return 0, errors.New("bad chunk size")
		}
		n = n<<4 | int64(v)
	}
	return n, nil
}
