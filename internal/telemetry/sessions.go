package telemetry

// omp session.jsonl parser (omp 19.2.1, session format version 3), checked against the real inkling sessions:
//   - `message` role `assistant`: one model request. message.timestamp (ms) is the request start; ttft and
//     duration are ms; completedAt (ms) is the end; usage {input, output, cacheRead, cacheWrite, totalTokens,
//     reasoningTokens (only when non-zero), cost}; stopReason; errorMessage; responseId (vLLM's chatcmpl-… id);
//     contextSnapshot.promptTokens (= input + cacheRead).
//   - `model_usage`: a model call outside the transcript (title, memory…). Entry timestamp is its end; duration,
//     ttft ms; purpose; usage. No responseId.
//   - `custom` tool_execution_start {toolCallId, toolName, startedAt} and `message` role `toolResult`
//     {toolCallId, timestamp ms, isError}: one tool call.
//   - `compaction` {tokensBefore, tokensAfter}; `session_init` {agent, modelRole, task} in subagent sessions.
//   - Subagent sessions: `<dir>/<name>.jsonl` keeps its children at `<dir>/<name>/<AgentId>.jsonl`, nested the
//     same way. `__advisor*.jsonl` are advisor transcripts. Files without a `session` header (changes.jsonl),
//     `*.bak` and lock files are not sessions.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ompUsage struct {
	Input           *float64        `json:"input"`
	Output          *float64        `json:"output"`
	CacheRead       *float64        `json:"cacheRead"`
	CacheWrite      *float64        `json:"cacheWrite"`
	ReasoningTokens *float64        `json:"reasoningTokens"`
	Cost            json.RawMessage `json:"cost"`
}

type ompMessage struct {
	Role            string          `json:"role"`
	Content         json.RawMessage `json:"content"`
	Timestamp       json.RawMessage `json:"timestamp"`
	TTFT            *float64        `json:"ttft"`
	Duration        *float64        `json:"duration"`
	CompletedAt     json.RawMessage `json:"completedAt"`
	StopReason      string          `json:"stopReason"`
	ErrorMessage    string          `json:"errorMessage"`
	ResponseID      string          `json:"responseId"`
	Model           string          `json:"model"`
	Usage           *ompUsage       `json:"usage"`
	ContextSnapshot *struct {
		PromptTokens *float64 `json:"promptTokens"`
	} `json:"contextSnapshot"`
	ToolCallID string `json:"toolCallId"`
	ToolName   string `json:"toolName"`
	IsError    bool   `json:"isError"`
}

type ompEntry struct {
	Type          string          `json:"type"`
	ID            string          `json:"id"`
	Timestamp     json.RawMessage `json:"timestamp"`
	Cwd           string          `json:"cwd"`
	ParentSession string          `json:"parentSession"`
	Agent         string          `json:"agent"`
	ModelRole     string          `json:"modelRole"`
	TokensBefore  *float64        `json:"tokensBefore"`
	TokensAfter   *float64        `json:"tokensAfter"`
	CustomType    string          `json:"customType"`
	Data          json.RawMessage `json:"data"`
	Purpose       string          `json:"purpose"`
	Duration      *float64        `json:"duration"`
	TTFT          *float64        `json:"ttft"`
	Usage         *ompUsage       `json:"usage"`
	StopReason    string          `json:"stopReason"`
	ErrorMessage  string          `json:"errorMessage"`
	Model         string          `json:"model"`
	Message       *ompMessage     `json:"message"`
}

// sessRequest is one model request seen in a session file.
type sessRequest struct {
	Kind       string // "assistant" or "model_usage"
	Purpose    string
	Start      *float64
	FirstToken *float64
	End        *float64
	Stop       string
	Error      string
	ResponseID string
	Model      string
	Session    string
	// usage
	Input, CacheRead, CacheWrite, Output, Reasoning *int64
	HasReasoningField                               bool
	PromptSnapshot                                  *int64
}

type sessTool struct {
	ID, Name   string
	Start, End *float64
	Error      bool
}

type sessCompaction struct {
	T                         *float64
	TokensBefore, TokensAfter *float64
}

type firstUser struct {
	T          *float64 `json:"-"`
	EntryT     *float64 `json:"-"`
	TextSHA256 string   `json:"text_sha256"`
	TextBytes  int      `json:"text_bytes"`
}

type session struct {
	Path, Key, Kind, Parent string
	ID, Cwd, Role           string
	ParentSession           string
	FirstUser               *firstUser
	FirstT, LastT           *float64
	Requests                []sessRequest
	Tools                   []*sessTool
	Compactions             []sessCompaction
	Exit                    string
	Malformed               int
	SHA256                  string
	Bytes                   int64
	Err                     string
}

type sessRef struct{ path, key, kind, parent string }

func hasSessionHeader(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	br := bufio.NewReader(f)
	for i := 0; i < 6; i++ {
		line, err := br.ReadBytes('\n')
		var e struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "session" {
			return true
		}
		if err != nil {
			return false
		}
	}
	return false
}

// discoverSessions expands the given session paths with their subagent and advisor sessions. Passing a subagent
// path too changes nothing.
func discoverSessions(paths []string) []sessRef {
	var out []sessRef
	seen := map[string]bool{}
	add := func(p, key, kind, parent string) bool {
		if seen[p] {
			return false
		}
		seen[p] = true
		out = append(out, sessRef{p, key, kind, parent})
		return true
	}
	var walk func(dir, parentKey string)
	walk = func(dir, parentKey string) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var names []string
		for _, e := range ents {
			if e.Type().IsRegular() {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if !strings.HasSuffix(name, ".jsonl") || strings.Contains(name, ".bak") || strings.HasPrefix(name, ".") {
				continue
			}
			p := filepath.Join(dir, name)
			if !hasSessionHeader(p) {
				continue
			}
			stem := strings.TrimSuffix(name, ".jsonl")
			key := stem
			if parentKey != "main" {
				key = parentKey + "/" + stem
			}
			kind := "subagent"
			if strings.HasPrefix(stem, "__advisor") {
				kind = "advisor"
			}
			if add(p, key, kind, parentKey) {
				if st, err := os.Lstat(filepath.Join(dir, stem)); err == nil && st.IsDir() {
					walk(filepath.Join(dir, stem), key)
				}
			}
		}
	}
	var abs []string
	for _, p := range paths {
		a, err := filepath.Abs(p)
		if err != nil {
			a = p
		}
		if r, err := filepath.EvalSymlinks(a); err == nil {
			a = r
		}
		abs = append(abs, a)
	}
	isInside := func(p string) bool { // inside another given session's folder: a subagent the walk finds
		for _, q := range abs {
			if q != p && strings.HasSuffix(q, ".jsonl") && strings.HasPrefix(p, strings.TrimSuffix(q, ".jsonl")+"/") {
				return true
			}
		}
		return false
	}
	nMain := 0
	for _, p := range abs {
		if isInside(p) || seen[p] {
			continue
		}
		key := "main"
		if nMain > 0 {
			key = strings.TrimSuffix(filepath.Base(p), ".jsonl")
		}
		nMain++
		if add(p, key, "main", "") && strings.HasSuffix(p, ".jsonl") {
			walk(strings.TrimSuffix(p, ".jsonl"), key)
		}
	}
	for _, p := range abs {
		if !seen[p] {
			add(p, strings.TrimSuffix(filepath.Base(p), ".jsonl"), "subagent", "")
		}
	}
	return out
}

func usageInt(v *float64) *int64 {
	if v == nil {
		return nil
	}
	return ptr(int64(*v))
}

func applyUsage(r *sessRequest, u *ompUsage) {
	if u == nil {
		return
	}
	r.Input, r.CacheRead, r.CacheWrite, r.Output = usageInt(u.Input), usageInt(u.CacheRead), usageInt(u.CacheWrite), usageInt(u.Output)
	r.Reasoning = usageInt(u.ReasoningTokens)
	r.HasReasoningField = u.ReasoningTokens != nil
}

func messageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func plusMS(t *float64, ms *float64) *float64 {
	if t == nil || ms == nil {
		return nil
	}
	return ptr(*t + *ms/1000)
}

func parseSession(ref sessRef) *session {
	s := &session{Path: ref.path, Key: ref.key, Kind: ref.kind, Parent: ref.parent}
	f, err := os.Open(ref.path)
	if err != nil {
		s.Err = errText(err)
		return s
	}
	defer f.Close()
	h := sha256.New()
	br := bufio.NewReaderSize(io.TeeReader(f, h), 1<<20)
	toolByID := map[string]*sessTool{}
	for {
		line, rerr := br.ReadBytes('\n')
		s.Bytes += int64(len(line))
		if len(strings.TrimSpace(string(line))) > 0 {
			s.entry(line, toolByID)
		}
		if rerr != nil {
			break
		}
	}
	s.SHA256 = hex.EncodeToString(h.Sum(nil))
	// Tool calls without a start event start at the end of the last request before their result.
	for _, tl := range s.Tools {
		if tl.Start != nil || tl.End == nil {
			continue
		}
		var best *float64
		for _, r := range s.Requests {
			if r.End != nil && *r.End <= *tl.End && (best == nil || *r.End > *best) {
				best = r.End
			}
		}
		if best == nil {
			best = tl.End
		}
		tl.Start = ptr(*best)
	}
	return s
}

func (s *session) entry(line []byte, toolByID map[string]*sessTool) {
	var d ompEntry
	if err := json.Unmarshal(line, &d); err != nil {
		s.Malformed++
		return
	}
	var et *float64
	if len(d.Timestamp) > 0 && d.Timestamp[0] == '"' {
		et = parseTimeRaw(d.Timestamp)
	}
	if et != nil {
		if s.FirstT == nil || *et < *s.FirstT {
			s.FirstT = ptr(*et)
		}
		if s.LastT == nil || *et > *s.LastT {
			s.LastT = ptr(*et)
		}
	}
	switch d.Type {
	case "session":
		s.ID, s.Cwd, s.ParentSession = d.ID, d.Cwd, d.ParentSession
	case "session_init":
		s.Role = d.Agent
		if s.Role == "" {
			s.Role = d.ModelRole
		}
	case "compaction":
		s.Compactions = append(s.Compactions, sessCompaction{et, d.TokensBefore, d.TokensAfter})
	case "custom":
		switch d.CustomType {
		case "tool_execution_start":
			var data struct {
				ToolCallID string          `json:"toolCallId"`
				ToolName   string          `json:"toolName"`
				StartedAt  json.RawMessage `json:"startedAt"`
			}
			_ = json.Unmarshal(d.Data, &data)
			st := parseTimeRaw(data.StartedAt)
			if st == nil {
				st = et
			}
			tl := &sessTool{ID: data.ToolCallID, Name: data.ToolName, Start: st}
			toolByID[data.ToolCallID] = tl
			s.Tools = append(s.Tools, tl)
		case "session_exit":
			var data struct {
				Reason string `json:"reason"`
			}
			_ = json.Unmarshal(d.Data, &data)
			s.Exit = data.Reason
		}
	case "model_usage":
		end := et
		var start *float64
		if end != nil && d.Duration != nil {
			start = ptr(*end - *d.Duration/1000)
		} else {
			start = end
		}
		r := sessRequest{Kind: "model_usage", Purpose: d.Purpose, Start: start, FirstToken: plusMS(start, d.TTFT),
			End: end, Stop: d.StopReason, Error: d.ErrorMessage, Model: d.Model, Session: s.Key}
		applyUsage(&r, d.Usage)
		s.Requests = append(s.Requests, r)
	case "message":
		m := d.Message
		if m == nil {
			return
		}
		switch m.Role {
		case "user":
			if s.FirstUser == nil {
				text := messageText(m.Content)
				sum := sha256.Sum256([]byte(text))
				t := parseTimeRaw(m.Timestamp)
				if t == nil {
					t = et
				}
				s.FirstUser = &firstUser{T: t, EntryT: et, TextSHA256: hex.EncodeToString(sum[:]), TextBytes: len(text)}
			}
		case "assistant":
			start := parseTimeRaw(m.Timestamp)
			end := parseTimeRaw(m.CompletedAt)
			if end == nil && start != nil && m.Duration != nil {
				end = plusMS(start, m.Duration)
			}
			if end == nil {
				end = et
			}
			if start == nil {
				start = et
			}
			r := sessRequest{Kind: "assistant", Start: start, FirstToken: plusMS(start, m.TTFT), End: end,
				Stop: m.StopReason, Error: m.ErrorMessage, ResponseID: m.ResponseID, Model: m.Model, Session: s.Key}
			applyUsage(&r, m.Usage)
			if m.ContextSnapshot != nil {
				r.PromptSnapshot = usageInt(m.ContextSnapshot.PromptTokens)
			}
			s.Requests = append(s.Requests, r)
		case "toolResult":
			t := parseTimeRaw(m.Timestamp)
			if t == nil {
				t = et
			}
			tl := toolByID[m.ToolCallID]
			if tl == nil {
				tl = &sessTool{ID: m.ToolCallID, Name: m.ToolName}
				toolByID[m.ToolCallID] = tl
				s.Tools = append(s.Tools, tl)
			}
			tl.End = t
			tl.Error = m.IsError
		}
	}
}

func loadSessions(paths []string) []*session {
	var out []*session
	for _, ref := range discoverSessions(paths) {
		out = append(out, parseSession(ref))
	}
	return out
}

// inWindow: t in [t0 - before, t_end + after].
func inWindow(t *float64, t0, tEnd, before, after float64) bool {
	return t != nil && *t >= t0-before && *t <= tEnd+after
}

// tokenTotals sums session usage. reasoning is null unless some request carries the field (omp writes
// reasoningTokens only when it is non-zero, so an absent field on a message means 0).
type tokenTotals struct {
	Input      int64  `json:"input"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
	Output     int64  `json:"output"`
	Reasoning  *int64 `json:"reasoning"`
	Requests   int    `json:"requests"`
	// usageSeen is false when no request had a usage block at all
	usageSeen bool
}

func totals(reqs []sessRequest) tokenTotals {
	var t tokenTotals
	var reason int64
	anyReason := false
	for _, r := range reqs {
		add := func(dst *int64, v *int64) {
			if v != nil {
				*dst += *v
				t.usageSeen = true
			}
		}
		add(&t.Input, r.Input)
		add(&t.CacheRead, r.CacheRead)
		add(&t.CacheWrite, r.CacheWrite)
		add(&t.Output, r.Output)
		if r.HasReasoningField {
			anyReason = true
			reason += *r.Reasoning
		}
	}
	if anyReason {
		t.Reasoning = &reason
	}
	t.Requests = len(reqs)
	return t
}

func countBy(xs []string) map[string]int {
	m := map[string]int{}
	for _, x := range xs {
		m[x]++
	}
	return m
}

// sessionSummary is the content of artifacts/telemetry/session-summary.json.
func sessionSummary(sessions []*session, t0, tEnd float64) map[string]any {
	type perSession struct {
		Path           string         `json:"path"`
		SHA256         string         `json:"sha256"`
		Bytes          int64          `json:"bytes"`
		Key            string         `json:"key"`
		Kind           string         `json:"kind"`
		Parent         string         `json:"parent"`
		ID             string         `json:"id"`
		Role           *string        `json:"role"`
		Cwd            string         `json:"cwd"`
		FirstUser      map[string]any `json:"first_user"`
		FirstT         *string        `json:"first_t"`
		LastT          *string        `json:"last_t"`
		Exit           *string        `json:"exit"`
		MalformedLines int            `json:"malformed_lines"`
		Error          *string        `json:"error"`
		Run            map[string]any `json:"run"`
		BeforeT0       tokenTotals    `json:"before_t0"`
	}
	var runAll, preAll []sessRequest
	var list []perSession
	for _, s := range sessions {
		var run, pre []sessRequest
		for _, r := range s.Requests {
			if inWindow(r.Start, t0, tEnd, 1, 0) {
				run = append(run, r)
			} else if r.Start != nil && *r.Start < t0-1 {
				pre = append(pre, r)
			}
		}
		runAll = append(runAll, run...)
		preAll = append(preAll, pre...)
		nTools, nToolErr := 0, 0
		for _, tl := range s.Tools {
			if inWindow(tl.Start, t0, tEnd, 1, 0) {
				nTools++
				if tl.Error {
					nToolErr++
				}
			}
		}
		nComp := 0
		for _, c := range s.Compactions {
			if inWindow(c.T, t0, tEnd, 0, 0) {
				nComp++
			}
		}
		var stops []string
		nAssist, nMU, nErr := 0, 0, 0
		for _, r := range run {
			stops = append(stops, r.Stop)
			if r.Kind == "assistant" {
				nAssist++
			} else {
				nMU++
			}
			if r.Error != "" || r.Stop == "error" || r.Stop == "aborted" {
				nErr++
			}
		}
		tt := totals(run)
		ps := perSession{Path: s.Path, SHA256: s.SHA256, Bytes: s.Bytes, Key: s.Key, Kind: s.Kind, Parent: s.Parent,
			ID: s.ID, Cwd: s.Cwd, FirstT: iso(s.FirstT), LastT: iso(s.LastT), MalformedLines: s.Malformed,
			Run: map[string]any{"input": tt.Input, "cache_read": tt.CacheRead, "cache_write": tt.CacheWrite,
				"output": tt.Output, "reasoning": tt.Reasoning, "requests": tt.Requests, "assistant": nAssist,
				"model_usage": nMU, "errors": nErr, "stop_reasons": countBy(stops), "tool_calls": nTools,
				"tool_errors": nToolErr, "compactions": nComp},
			BeforeT0: totals(pre)}
		if s.Role != "" {
			ps.Role = ptr(s.Role)
		}
		if s.Exit != "" {
			ps.Exit = ptr(s.Exit)
		}
		if s.Err != "" {
			ps.Error = ptr(s.Err)
		}
		if fu := s.FirstUser; fu != nil {
			ps.FirstUser = map[string]any{"t": iso(fu.T), "entry_t": iso(fu.EntryT), "text_sha256": fu.TextSHA256,
				"text_bytes": fu.TextBytes}
		}
		list = append(list, ps)
	}
	return map[string]any{"version": 1, "window": map[string]any{"t0": isoS(t0), "t_end": isoS(tEnd)},
		"run_window_rule": "requests and tool calls that start in [t0 - 1 s, t_end]; compactions in [t0, t_end]",
		"sessions":        list, "run_totals": totals(runAll), "before_t0_totals": totals(preAll)}
}
