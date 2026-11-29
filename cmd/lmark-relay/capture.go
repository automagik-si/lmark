package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"strings"
	"time"

	"automagik.si/lmark/internal/record"
)

type capture struct {
	root   string
	id     string
	events *record.Producer
}

type capturedRequest struct {
	id, target                string
	request, response         *record.Blob
	requestHead, responseHead record.HTTPMeta
	sent, answered            bool
}

func observed(at epoch) time.Time {
	return time.Unix(0, int64(float64(at)*1e9)).UTC()
}

func optionalTime(at epoch) *time.Time {
	if at == 0 {
		return nil
	}
	t := observed(at)
	return &t
}

func (t *tracker) captureOpen(r *request, now epoch) {
	c := t.capture
	if c == nil {
		return
	}
	id := fmt.Sprintf("%s/%s/%d/%d", c.id, t.captureSession, t.cid, r.n)
	r.capture = &capturedRequest{id: id, request: record.NewBody(c.root), response: record.NewBody(c.root)}
	if t.captured == nil {
		t.captured = make(map[int]*request)
	}
	t.captured[r.n] = r
	c.events.Emit("request_open", observed(now), record.RequestOpen{ID: id, Connection: t.cid, Ordinal: r.n})
}

func (t *tracker) gap(why string, at time.Time) {
	if t.capture != nil {
		t.capture.events.Emit("capture_gap", at, why)
	}
}

func (t *tracker) captureTerminal(r *request, now epoch, how string) {
	if r.capture == nil {
		return
	}
	c := r.capture
	if how == "" {
		if !c.sent || !c.answered {
			return
		}
		how = "complete"
	}
	delete(t.captured, r.n)
	r.capture = nil
	path := capturePath(c.target)
	e := record.Terminal{
		ID: c.id, Method: r.method, Path: path, Status: r.status, RequestHeaders: c.requestHead, ResponseHeaders: c.responseHead,
		Start: observed(r.tStart), FirstResponse: optionalTime(r.tResp), FirstBody: optionalTime(r.tBody),
		End: observed(now), Completion: how,
	}
	e.ModelAnswer = r.method == "POST" && answerPath(path) && r.status/100 == 2
	if e.ModelAnswer {
		e.Model, e.Usage, e.Missing = inspectAnswer(c.response, c.responseHead)
		if e.Model != "" {
			e.Source = "relay response"
		}
	}
	var errA, errB error
	e.Request, errA = c.request.Finish()
	e.Response, errB = c.response.Finish()
	if errors.Join(errA, errB) != nil {
		t.gap("body_spool_write_failed", e.End)
	}
	if r.method == "" || path == "" {
		t.gap("request_head_unparsed", e.End)
	}
	t.capture.events.Emit("request_terminal", e.End, e)
}

func capturePath(raw string) string {
	target, err := url.ParseRequestURI(raw)
	if err != nil || target.User != nil {
		return ""
	}
	return target.EscapedPath()
}

func answerPath(path string) bool {
	switch path {
	case "/v1/chat/completions", "/v1/completions", "/v1/responses", "/v1/embeddings", "/v1/messages":
		return true
	}
	// Unknown POST operations with successful responses need attribution too.
	return strings.HasPrefix(path, "/v1/")
}

const answerLimit = 16 << 20

func inspectAnswer(blob *record.Blob, headers record.HTTPMeta) (string, map[string]int64, string) {
	f, err := blob.Open()
	if err != nil {
		return "", nil, "response body unavailable"
	}
	defer f.Close()
	var input io.Reader = f
	switch strings.ToLower(strings.TrimSpace(headers.ContentEncoding)) {
	case "", "identity":
	case "gzip":
		z, err := gzip.NewReader(f)
		if err != nil {
			return "", nil, "invalid gzip response"
		}
		defer z.Close()
		input = z
	default:
		return "", nil, "unsupported response content encoding"
	}
	var model string
	var usage map[string]int64
	conflicting := false
	add := func(data []byte) {
		var e struct {
			Model    string                     `json:"model"`
			Object   string                     `json:"object"`
			Type     string                     `json:"type"`
			Choices  []json.RawMessage          `json:"choices"`
			Data     []json.RawMessage          `json:"data"`
			Usage    map[string]json.RawMessage `json:"usage"`
			Response *struct {
				Model  string                     `json:"model"`
				Object string                     `json:"object"`
				Usage  map[string]json.RawMessage `json:"usage"`
			} `json:"response"`
			Message *struct {
				Model string                     `json:"model"`
				Type  string                     `json:"type"`
				Usage map[string]json.RawMessage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(data, &e) != nil {
			return
		}
		id := ""
		switch {
		case e.Choices != nil && (e.Object == "chat.completion" || e.Object == "chat.completion.chunk" || e.Object == "text_completion"):
			id = e.Model
		case e.Object == "response" || e.Type == "message" || (e.Object == "list" && e.Data != nil):
			id = e.Model
		case e.Response != nil && e.Response.Object == "response" && strings.HasPrefix(e.Type, "response."):
			id, e.Usage = e.Response.Model, e.Response.Usage
		case e.Message != nil && e.Type == "message_start" && e.Message.Type == "message":
			id, e.Usage = e.Message.Model, e.Message.Usage
		case e.Type != "message_delta":
			return
		}
		if modelIdentity.MatchString(id) {
			conflicting = conflicting || (model != "" && model != id)
			model = id
		}
		for _, key := range []string{"prompt_tokens", "completion_tokens", "cached_tokens", "reasoning_tokens", "total_tokens", "input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"} {
			raw, ok := e.Usage[key]
			var n int64
			if ok && string(raw) != "null" && json.Unmarshal(raw, &n) == nil && n >= 0 {
				if usage == nil {
					usage = make(map[string]int64)
				}
				usage[key] = n
			}
		}
	}
	media, _, _ := mime.ParseMediaType(headers.ContentType)
	if media == "text/event-stream" {
		sc := bufio.NewScanner(input)
		sc.Buffer(make([]byte, 16<<10), answerLimit)
		sc.Split(sseLine)
		var frame []byte
		for sc.Scan() {
			line := sc.Bytes()
			if len(line) == 0 {
				add(frame)
				frame = frame[:0]
			} else if field, value, _ := bytes.Cut(line, []byte(":")); bytes.Equal(field, []byte("data")) {
				value, _ = bytes.CutPrefix(value, []byte(" "))
				if len(frame)+len(value)+1 > answerLimit {
					return "", usage, "SSE event exceeded attribution limit"
				}
				frame = append(append(frame, value...), '\n')
			}
		}
		if sc.Err() != nil {
			return "", usage, "SSE metadata unreadable"
		}
	} else {
		body, err := io.ReadAll(io.LimitReader(input, answerLimit+1))
		if err != nil || len(body) > answerLimit {
			return "", usage, "JSON response unreadable or exceeded attribution limit"
		}
		add(body)
	}
	if conflicting {
		return "", usage, "conflicting response model IDs"
	}
	if model == "" {
		return "", usage, "no complete response model envelope"
	}
	return model, usage, ""
}

// sseLine recognizes CRLF, LF and CR. An unterminated line cannot complete
// an SSE event in a witnessed prefix.
func sseLine(data []byte, eof bool) (int, []byte, error) {
	for i, b := range data {
		switch b {
		case '\n':
			return i + 1, data[:i], nil
		case '\r':
			if i+1 == len(data) && !eof {
				return 0, nil, nil
			}
			n := i + 1
			if n < len(data) && data[n] == '\n' {
				n++
			}
			return n, data[:i], nil
		}
	}
	return 0, nil, nil
}
