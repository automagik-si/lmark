// Package session reads omp's session.jsonl files (main session and subagent sessions) for the run record.
//
// omp 19.2.1 writes one JSON object per line. The shapes used here, as seen in real sessions:
//
//	{"type":"session","version":3,"id","timestamp","cwd","parentSession"?}        header
//	{"type":"message","id","parentId","timestamp":"<ISO Z>","message":{"role":"user"|"assistant"|"toolResult",
//	   "content":[{"type":"text","text"},{"type":"toolCall",...}],"model","usage":{input,output,cacheRead,
//	   cacheWrite,reasoningTokens?,cost:{total}},"stopReason","completedAt"}}
//	{"type":"model_usage","purpose","model","usage"}                              omp's own model calls (title, ...)
//	{"type":"compaction",...}
//	{"type":"custom","customType":"tool_execution_start"|...}
//
// Main sessions are <session-dir>/<time>_<uuid>.jsonl. Subagents are <session path without .jsonl>/<Agent>.jsonl,
// nested the same way; __advisor*.jsonl files are advisor transcripts. changes.jsonl, *.bak and .<name>.lock.os are
// not sessions: a file counts as a session only when it has a "session" header line.
package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Event is one decoded line.
type Event = map[string]any

// ReadEvents decodes every JSON line of a file; lines that do not decode are skipped.
func ReadEvents(path string) []Event {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<30)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e Event
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.UseNumber()
		if dec.Decode(&e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// ParseTS reads an ISO 8601 timestamp or epoch milliseconds.
func ParseTS(v any) (time.Time, bool) {
	switch x := v.(type) {
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z07:00"} {
			if t, err := time.Parse(layout, x); err == nil {
				return t, true
			}
		}
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return fromEpoch(f), true
		}
	case float64:
		return fromEpoch(x), true
	case int64:
		return fromEpoch(float64(x)), true
	}
	return time.Time{}, false
}

func fromEpoch(f float64) time.Time {
	if f > 1e11 { // milliseconds
		return time.UnixMilli(int64(f)).UTC()
	}
	sec := int64(f)
	return time.Unix(sec, int64((f-float64(sec))*1e9)).UTC()
}

// Files are the session files under one --session-dir.
type Files struct {
	Main      []string `json:"main"`
	Subagents []string `json:"subagents"`
	Advisors  []string `json:"advisors"`
}

// All lists every session file.
func (f Files) All() []string {
	out := append([]string{}, f.Main...)
	out = append(out, f.Subagents...)
	return append(out, f.Advisors...)
}

func hasHeader(path string) (Event, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for i := 0; i < 3 && sc.Scan(); i++ {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && e["type"] == "session" {
			return e, true
		}
	}
	return nil, false
}

// Find lists the session files under dir.
func Find(dir string) Files {
	var out Files
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".jsonl") || name == "changes.jsonl" || strings.HasPrefix(name, ".") {
			return nil
		}
		hdr, ok := hasHeader(p)
		if !ok {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		nested := strings.Contains(rel, string(filepath.Separator))
		switch {
		case strings.HasPrefix(name, "__advisor"):
			out.Advisors = append(out.Advisors, p)
		case nested || hdr["parentSession"] != nil:
			out.Subagents = append(out.Subagents, p)
		default:
			out.Main = append(out.Main, p)
		}
		return nil
	})
	sort.Strings(out.Main)
	sort.Strings(out.Subagents)
	sort.Strings(out.Advisors)
	return out
}

// MessageText joins the text parts of a message with no separator and no normalisation.
func MessageText(msg map[string]any) string {
	switch c := msg["content"].(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, it := range c {
			if m, ok := it.(map[string]any); ok && m["type"] == "text" {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

func eventTime(e Event) (time.Time, bool) {
	if t, ok := ParseTS(e["timestamp"]); ok {
		return t, true
	}
	if m, ok := e["message"].(map[string]any); ok {
		return ParseTS(m["timestamp"])
	}
	return time.Time{}, false
}

// FirstUserMessage returns the text and time of the earliest first user message across the main session files.
func FirstUserMessage(paths []string) (string, time.Time, bool) {
	var text string
	var at time.Time
	found := false
	for _, p := range paths {
		for _, e := range ReadEvents(p) {
			m, ok := e["message"].(map[string]any)
			if e["type"] != "message" || !ok || m["role"] != "user" {
				continue
			}
			t, _ := eventTime(e)
			if !found || (!t.IsZero() && t.Before(at)) {
				text, at, found = MessageText(m), t, true
			}
			break
		}
	}
	return text, at, found
}

// Tokens are token counts; nil means not reported.
type Tokens struct {
	Input, CacheRead, CacheWrite, Output, Reasoning *int64
}

func num(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		if f, err := x.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(x), true
	}
	return 0, false
}

func numF(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	}
	return 0, false
}

func add(dst **int64, v any) {
	if n, ok := num(v); ok {
		if *dst == nil {
			*dst = new(int64)
		}
		**dst += n
	}
}

func (t *Tokens) add(u map[string]any) {
	add(&t.Input, u["input"])
	add(&t.CacheRead, u["cacheRead"])
	add(&t.CacheWrite, u["cacheWrite"])
	add(&t.Output, u["output"])
	add(&t.Reasoning, u["reasoningTokens"])
}

// ModelUsage is usage for one model or one auxiliary purpose.
type ModelUsage struct {
	Model    string
	Purpose  string
	Requests int64
	Tokens   Tokens
}

// Summary is usage over a set of session files.
type Summary struct {
	Tokens        Tokens
	Requests      int64 // assistant messages, all sessions
	Turns         int64 // assistant messages of the main sessions
	ToolCalls     int64
	Compactions   int64
	Subagents     int64
	Errors        int64
	CostTotal     float64
	CostSeen      bool
	PerModel      []*ModelUsage
	Auxiliary     []*ModelUsage
	FirstEvent    time.Time
	LastEvent     time.Time
	LastAssistant time.Time // end of the last assistant message of the main sessions
	StopReason    string
	Models        map[string]int64
	// ReasoningReported is true when any assistant message carried reasoningTokens (omp omits it when 0).
	ReasoningReported bool
}

// Summarize reads usage from the files. Only events with from <= ts <= to count when from or to is set.
func Summarize(f Files, from, to time.Time) Summary {
	s := Summary{Subagents: int64(len(f.Subagents)), Models: map[string]int64{}}
	perModel := map[string]*ModelUsage{}
	aux := map[string]*ModelUsage{}
	inside := func(t time.Time, ok bool) bool {
		if !ok {
			return true
		}
		return (from.IsZero() || !t.Before(from.Add(-time.Millisecond))) && (to.IsZero() || !t.After(to.Add(time.Millisecond)))
	}
	isMain := map[string]bool{}
	for _, p := range f.Main {
		isMain[p] = true
	}
	for _, p := range f.All() {
		for _, e := range ReadEvents(p) {
			t, ok := eventTime(e)
			if ok {
				if s.FirstEvent.IsZero() || t.Before(s.FirstEvent) {
					s.FirstEvent = t
				}
				if t.After(s.LastEvent) {
					s.LastEvent = t
				}
			}
			if !inside(t, ok) {
				continue
			}
			switch e["type"] {
			case "compaction":
				s.Compactions++
			case "model_usage":
				purpose, _ := e["purpose"].(string)
				if purpose == "" {
					purpose = "unknown"
				}
				a := aux[purpose]
				if a == nil {
					a = &ModelUsage{Purpose: purpose}
					a.Model, _ = e["model"].(string)
					aux[purpose] = a
				}
				a.Requests++
				u, _ := e["usage"].(map[string]any)
				a.Tokens.add(u)
				s.cost(u)
			case "message":
				m, _ := e["message"].(map[string]any)
				if m == nil || m["role"] != "assistant" {
					continue
				}
				s.Requests++
				if isMain[p] {
					s.Turns++
				}
				u, _ := m["usage"].(map[string]any)
				s.Tokens.add(u)
				if _, has := u["reasoningTokens"]; has {
					s.ReasoningReported = true
				}
				model, _ := m["model"].(string)
				if model == "" {
					model = "unknown"
				}
				pm := perModel[model]
				if pm == nil {
					pm = &ModelUsage{Model: model}
					perModel[model] = pm
				}
				pm.Requests++
				pm.Tokens.add(u)
				s.Models[model]++
				s.cost(u)
				if c, ok := m["content"].([]any); ok {
					for _, it := range c {
						if im, ok := it.(map[string]any); ok {
							switch im["type"] {
							case "toolCall", "tool_use", "toolUse":
								s.ToolCalls++
							}
						}
					}
				}
				if m["errorMessage"] != nil || m["stopReason"] == "error" {
					s.Errors++
				}
				if isMain[p] {
					end, ok := ParseTS(m["completedAt"])
					if !ok {
						end = t
					}
					if end.After(s.LastAssistant) {
						s.LastAssistant = end
					}
					s.StopReason, _ = m["stopReason"].(string)
				}
			}
		}
	}
	for _, k := range sortedKeys(perModel) {
		s.PerModel = append(s.PerModel, perModel[k])
	}
	for _, k := range sortedKeys(aux) {
		s.Auxiliary = append(s.Auxiliary, aux[k])
	}
	return s
}

func (s *Summary) cost(u map[string]any) {
	if c, ok := u["cost"].(map[string]any); ok {
		if v, ok := numF(c["total"]); ok {
			s.CostTotal += v
			s.CostSeen = true
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Request is one model request seen in a session (an assistant message or a model_usage call).
type Request struct {
	At      time.Time
	Purpose string
	Tokens  Tokens
}

// Requests lists every model request in the files with its time.
func Requests(f Files) []Request {
	var out []Request
	for _, p := range f.All() {
		for _, e := range ReadEvents(p) {
			t, _ := eventTime(e)
			switch e["type"] {
			case "model_usage":
				r := Request{At: t, Purpose: "unknown"}
				if s, ok := e["purpose"].(string); ok && s != "" {
					r.Purpose = s
				}
				u, _ := e["usage"].(map[string]any)
				r.Tokens.add(u)
				out = append(out, r)
			case "message":
				m, _ := e["message"].(map[string]any)
				if m != nil && m["role"] == "assistant" {
					r := Request{At: t, Purpose: "turn"}
					u, _ := m["usage"].(map[string]any)
					r.Tokens.add(u)
					out = append(out, r)
				}
			}
		}
	}
	return out
}

// Signature is a cheap fingerprint of a directory tree: file count, total bytes and newest modification.
type Signature struct {
	Files  int64
	Bytes  int64
	Newest int64 // unix nanoseconds
}

// TreeSignature fingerprints everything under root (symlinks are not followed).
func TreeSignature(root string) Signature {
	var s Signature
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		s.Files++
		s.Bytes += info.Size()
		if ns := info.ModTime().UnixNano(); ns > s.Newest {
			s.Newest = ns
		}
		return nil
	})
	return s
}

// SkillsAndContextFiles lists skills and context files omp reports as loaded, from custom events (best effort).
func SkillsAndContextFiles(f Files) ([]string, []string) {
	skills, ctx := map[string]bool{}, map[string]bool{}
	for _, p := range f.Main {
		for _, e := range ReadEvents(p) {
			if e["type"] != "custom" {
				continue
			}
			ct, _ := e["customType"].(string)
			data, _ := e["data"].(map[string]any)
			if data == nil {
				continue
			}
			if strings.Contains(ct, "skill") {
				if n, ok := data["name"].(string); ok && n != "" {
					skills[n] = true
				}
			}
			if strings.Contains(ct, "context") && strings.Contains(ct, "file") {
				if n, ok := data["path"].(string); ok && n != "" {
					ctx[n] = true
				}
			}
		}
	}
	return sortedKeys(skills), sortedKeys(ctx)
}
