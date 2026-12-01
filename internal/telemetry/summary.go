package telemetry

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	graceS        = 5.0   // infra evidence: events up to this long after t_end still count (cadence, clock offset)
	enginePreS    = 120.0 // engine log excerpt starts this long before t0
	restartMergeS = 120.0
)

// ctx holds everything the summariser reads from one run directory.
type ctx struct {
	cfg          Config
	runDir       string
	meta         *collectorsMeta
	clockOffset  float64
	utcOffset    float64
	sysStart     map[string]string
	sysStop      map[string]string
	series       *metricSeries
	cards        map[int][]gpuSample
	relay        *relayLog
	relaySource  string
	relayNote    string
	baseline     *baselineFile
	streamYear   int
	stream       *engineStream
	streamLoaded bool
}

func loadCtx(cfg Config, runDir string) *ctx {
	c := &ctx{cfg: cfg, runDir: runDir}
	var m collectorsMeta
	if readJSON(filepath.Join(runDir, ArtifactCollectors), &m) == nil && m.Started != nil {
		c.meta = &m
		var offs []float64
		snaps := []*snapshot{&m.Started.Snapshot}
		if m.Stopped != nil {
			snaps = append(snaps, &m.Stopped.Snapshot)
		}
		for _, s := range snaps {
			if s.Clock != nil {
				offs = append(offs, s.Clock.OffsetS)
			}
		}
		for _, o := range offs {
			c.clockOffset += o / float64(len(offs))
		}
		if in := m.Started.Snapshot.Info; in != nil {
			c.utcOffset = in.UTCOffsetS
			c.sysStart = in.Systemd
		}
		if m.Stopped != nil && m.Stopped.Snapshot.Info != nil {
			c.sysStop = m.Stopped.Snapshot.Info.Systemd
		}
	}
	c.series = loadMetricSeries(filepath.Join(runDir, ArtifactMetrics), c.clockOffset)
	c.cards = readNvidia(filepath.Join(runDir, ArtifactNvidia), c.utcOffset, c.clockOffset)
	if l := loadRelayLog(filepath.Join(runDir, ArtifactRelayLog)); l != nil {
		c.relay, c.relaySource = l, ArtifactRelayLog
	} else if c.meta != nil && c.meta.Stopped == nil && c.meta.Started.Relay.Size != nil {
		// Not stopped yet (InfraEvidence before Stop): read the live relay log from the offset noted at Start.
		if f, err := os.Open(cfg.RelayLog); err == nil {
			if _, err := f.Seek(*c.meta.Started.Relay.Size, 0); err == nil {
				c.relay, c.relaySource = parseRelayLog(bufio.NewReader(f)), cfg.RelayLog+" (live)"
			}
			f.Close()
		}
	}
	if c.relay == nil {
		switch {
		case c.meta != nil && c.meta.Stopped != nil && c.meta.Stopped.Relay.Reason != "":
			c.relayNote = c.meta.Stopped.Relay.Reason
		case c.meta == nil:
			c.relayNote = "telemetry collectors did not run (no collectors.json)"
		default:
			c.relayNote = "no relay log for this run (" + ArtifactRelayLog + " missing)"
		}
	}
	var bl baselineFile
	if readJSON(filepath.Join(runDir, ArtifactBaseline), &bl) == nil {
		c.baseline = &bl
	}
	return c
}

func yearOf(t float64) int { return fromEpoch(t).Year() }

func (c *ctx) engineStream(year int) *engineStream {
	if !c.streamLoaded || c.streamYear != year {
		c.stream = loadEngineStream(filepath.Join(c.runDir, ArtifactEngineStream), year, c.utcOffset, c.clockOffset)
		c.streamYear, c.streamLoaded = year, true
	}
	return c.stream
}

func (c *ctx) collectorsRan() bool { return c.meta != nil }

// ------------------------------------------------------------------------------------------------ detectors

type event struct {
	t    float64
	text string
}

// detectRestarts returns engine (re)starts in [ta, tb], one per restart (signals within 120 s merged): a change of
// process_start_time_seconds in the scrape, an engine start line in the live engine log, a rewritten log, and a
// changed systemd InvocationID or ExecMainPID between the start and stop snapshots. NRestarts is shown but not
// used: it counts only systemd's own automatic restarts.
func (c *ctx) detectRestarts(ta, tb float64) []event {
	var sig []event
	for _, ch := range c.series.changes(kPStart, ta-30, tb) {
		if ch.old != nil && ch.new != nil && *ch.new != *ch.old {
			ts := *ch.new - c.clockOffset
			if ts < ta-60 || ts > tb {
				ts = ch.t
			}
			sig = append(sig, event{ts, sprintf("process_start_time_seconds %.0f -> %.0f", *ch.old, *ch.new)})
		}
	}
	for _, ln := range c.engineStream(yearOf(ta)).window(ta, tb) {
		if ln.src != "live" {
			continue
		}
		if reEngineStart.MatchString(ln.text) {
			sig = append(sig, event{*ln.t, "engine log: " + trunc(ln.text, 120)})
		}
		if reLogReplaced.MatchString(ln.text) {
			sig = append(sig, event{*ln.t, "engine log rewritten: " + trunc(ln.text, 120)})
		}
	}
	a, b := c.sysStart, c.sysStop
	if a != nil && b != nil && (a["InvocationID"] != b["InvocationID"] || a["ExecMainPID"] != b["ExecMainPID"]) {
		if te := parseTimeString(b["ActiveEnterTimestamp"]); te != nil {
			t := *te - c.clockOffset
			if t >= ta-60 && t <= tb {
				sig = append(sig, event{t, sprintf("systemd %s: pid %s -> %s, InvocationID changed, NRestarts %s -> %s",
					c.cfg.EngineUnit, a["ExecMainPID"], b["ExecMainPID"], a["NRestarts"], b["NRestarts"])})
			}
		}
	}
	sort.SliceStable(sig, func(i, j int) bool { return sig[i].t < sig[j].t })
	var out []event
	for _, s := range sig {
		if n := len(out); n > 0 && s.t-out[n-1].t <= restartMergeS {
			out[n-1].text += "; " + s.text
			continue
		}
		out = append(out, s)
	}
	return out
}

// detectOOM: CUDA OOM lines in the engine log (repeats within 5 s merged), build-host kernel OOM kills, and the
// engine unit ending with Result=oom-kill. hostOK is false when the build host's kernel log could not be read.
func (c *ctx) detectOOM(ta, tb float64) (ev []event, hostOK bool) {
	var last *float64
	for _, ln := range c.engineStream(yearOf(ta)).window(ta, tb) {
		if !reOOM.MatchString(ln.text) {
			continue
		}
		if last == nil || *ln.t-*last > 5 {
			ev = append(ev, event{*ln.t, "engine log: " + trunc(ln.text, 140)})
		}
		last = ln.t
	}
	kills, ok := hostOOMKills(c.cfg, ta, tb)
	for _, k := range kills {
		ev = append(ev, event{k.t, sprintf("build-host kernel OOM kill: pid %d (%s)", k.pid, k.name)})
	}
	if c.sysStop != nil && c.sysStop["Result"] == "oom-kill" {
		ev = append(ev, event{tb, sprintf("systemd %s Result=oom-kill", c.cfg.EngineUnit)})
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].t < ev[j].t })
	return ev, ok
}

var reHardScrape = regexp.MustCompile(`Refused|Reset|RemoteDisconnected|BrokenPipe|HTTP 5`)

// scrapeFailures returns /metrics failures in [ta, tb] that count as a failed health check: connection refused
// or reset, a 5xx, or 3 or more failed scrapes in a row (each waits up to 5 s).
func (c *ctx) scrapeFailures(ta, tb float64) []timedText {
	errs := c.series.errorsIn(ta, tb)
	if len(errs) == 0 {
		return nil
	}
	hard := false
	type mark struct {
		t  float64
		ok bool
	}
	var all []mark
	for _, e := range errs {
		all = append(all, mark{e.t, false})
		if reHardScrape.MatchString(e.text) {
			hard = true
		}
	}
	for _, t := range c.series.samplesIn(ta, tb) {
		all = append(all, mark{t, true})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].t < all[j].t })
	run, best := 0, 0
	for _, m := range all {
		if m.ok {
			run = 0
		} else {
			run++
			best = max(best, run)
		}
	}
	if hard || best >= 3 {
		return errs
	}
	return nil
}

// ------------------------------------------------------------------------------------------------ infra evidence

// InfraEvidence returns evidence lines per RFC-0003 section 7 (engine restarted, engine health check failed,
// relay dropped a connection mid-stream, sandbox or host failure) for [tEnd - window, tEnd + 5 s]; empty when
// there are none. It works before or after Stop.
func (c *Collector) InfraEvidence(runDir string, tEndT time.Time, window time.Duration) ([]string, error) {
	cx := loadCtx(c.cfg, runDir)
	tEnd := epoch(tEndT)
	ta, tb := tEnd-window.Seconds(), tEnd+graceS
	lines := []string{}
	if cx.sysStop == nil { // not stopped yet, or the stop snapshot failed: take one now
		snap := takeSnapshot(c.cfg, false)
		if snap.Error != "" {
			lines = append(lines, sprintf("host failure: inference container unreachable at %s: %s",
				isoS(snap.T), trunc(snap.Error, 160)))
		} else if snap.Info != nil {
			cx.sysStop = snap.Info.Systemd
		}
	} else if cx.meta != nil && cx.meta.Stopped != nil && cx.meta.Stopped.Snapshot.Error != "" {
		lines = append(lines, sprintf("host failure: inference container unreachable at %s: %s",
			isoS(cx.meta.Stopped.Snapshot.T), trunc(cx.meta.Stopped.Snapshot.Error, 160)))
	}
	for _, e := range cx.detectRestarts(ta, tb) {
		lines = append(lines, sprintf("engine restarted at %s: %s", isoS(e.t), e.text))
	}
	if s := cx.sysStop; s != nil && (s["LoadState"] == "" || s["LoadState"] == "loaded") &&
		s["ActiveState"] != "" && s["ActiveState"] != "active" {
		lines = append(lines, sprintf("engine health check failed: unit %s is %s/%s (Result=%s)",
			c.cfg.EngineUnit, s["ActiveState"], s["SubState"], s["Result"]))
	}
	if f := cx.scrapeFailures(ta, tb); len(f) > 0 {
		lines = append(lines, sprintf("engine health check failed: %d failed /metrics scrapes from %s to %s, first: %s",
			len(f), isoS(f[0].t), isoS(f[len(f)-1].t), trunc(f[0].text, 120)))
	}
	for _, ln := range cx.engineStream(yearOf(ta)).window(ta, tb) {
		if reFatal.MatchString(ln.text) {
			lines = append(lines, sprintf("engine health check failed: engine log at %s: %s", isoS(*ln.t), trunc(ln.text, 140)))
			break
		}
	}
	if cx.relay != nil {
		for _, e := range cx.relay.of("drop", ta, tb) {
			var rq relayReq
			if e.Req != nil {
				rq = *e.Req
			}
			lines = append(lines, sprintf("relay dropped a connection mid-stream at %s: conn %s, %s side (%s), "+
				"request %s %s started %s, %s response bytes", isoS(e.T), i64s(e.C), e.Side, e.How, rq.Method, rq.Path,
				strOr(iso(rq.TStart), "?"), i64s(rq.RespBody)))
		}
		for _, e := range cx.relay.of("relay_start", ta, tb) {
			lines = append(lines, sprintf("relay restarted at %s (pid %s, previous %s)", isoS(e.T), i64s(e.PID),
				strings.TrimSpace(string(e.Prev))))
		}
		for _, e := range cx.relay.of("relay_stopping", ta, tb) {
			lines = append(lines, sprintf("relay stopped at %s with %s open connections", isoS(e.T), intS(e.Active)))
		}
		for _, e := range cx.relay.of("pump_error", ta, tb) {
			lines = append(lines, sprintf("host failure: relay could not start incus exec at %s: %s", isoS(e.T),
				trunc(string(e.raw), 160)))
		}
	}
	ooms, _ := cx.detectOOM(ta, tb)
	for _, e := range ooms {
		lines = append(lines, sprintf("host failure: out of memory at %s: %s", isoS(e.t), e.text))
	}
	return lines, nil
}

func i64s(v *int64) string {
	if v == nil {
		return "?"
	}
	return sprintf("%d", *v)
}

func intS(v *int) string {
	if v == nil {
		return "?"
	}
	return sprintf("%d", *v)
}

func strOr(s *string, def string) string {
	if s == nil {
		return def
	}
	return *s
}

// ------------------------------------------------------------------------------------------------ summarize

// reqItem is a request of this run, from the relay or a session file, with host-clock times.
type reqItem struct {
	start, firstToken, end        *float64
	promptTokens, cachedTokens    *int64
	outputTokens, reasoningTokens *int64
	id, session, kind, dropped    string
	status                        *int
}

// Summarize returns the telemetry block and its missing entries, and writes
// artifacts/telemetry/session-summary.json, artifacts/telemetry/telemetry-detail.json and the engine log excerpt
// artifacts/logs/engine.log (t0 - 120 s to t_end + 5 s). sessionPaths may hold only the main session: subagent
// sessions next to it are found automatically.
func (c *Collector) Summarize(runDir string, t0T, tEndT time.Time, sessionPaths []string) (json.RawMessage, json.RawMessage, error) {
	if err := ensureDirs(runDir); err != nil {
		return nil, nil, err
	}
	cx := loadCtx(c.cfg, runDir)
	block, missing, detail, ssum := summarize(cx, epoch(t0T), epoch(tEndT), sessionPaths)
	if err := writeJSON(filepath.Join(runDir, ArtifactSessionSummary), ssum); err != nil {
		return nil, nil, err
	}
	if err := writeJSON(filepath.Join(runDir, ArtifactDetail), detail); err != nil {
		return nil, nil, err
	}
	bj, err := json.Marshal(block)
	if err != nil {
		return nil, nil, err
	}
	mj, err := json.Marshal(missing)
	if err != nil {
		return nil, nil, err
	}
	return bj, mj, nil
}

func i64(v int64) *int64 { return &v }

func f64(v float64) *float64 { return &v }

func fptrI(v *int64) *float64 {
	if v == nil {
		return nil
	}
	return ptr(float64(*v))
}

func summarize(cx *ctx, t0, tEnd float64, sessionPaths []string) (*Block, []Missing, map[string]any, map[string]any) {
	wall := tEnd - t0
	B := newBuilder()
	detail := map[string]any{"version": 1, "window": map[string]any{"t0": isoS(t0), "t_end": isoS(tEnd),
		"wall_s": r3(wall)}, "clock_offset_s": cx.clockOffset}

	// ---- sessions
	sess := loadSessions(sessionPaths)
	ssum := sessionSummary(sess, t0, tEnd)
	var runReqs []sessRequest
	var tools []interval
	haveSessions := false
	for _, s := range sess {
		if s.SHA256 != "" && s.Err == "" {
			haveSessions = true
		}
		for _, r := range s.Requests {
			if inWindow(r.Start, t0, tEnd, 1, 0) {
				runReqs = append(runReqs, r)
			}
		}
		for _, tl := range s.Tools {
			if tl.Start == nil || *tl.Start > tEnd || (tl.End != nil && *tl.End < t0) {
				continue
			}
			e := tEnd
			if tl.End != nil {
				e = *tl.End
			}
			tools = append(tools, interval{*tl.Start, e})
		}
	}
	sort.SliceStable(runReqs, func(i, j int) bool { return *runReqs[i].Start < *runReqs[j].Start })
	detail["sessions"] = len(sess)

	// ---- engine window samples
	S := cx.series
	baseT := S.sampleAtOrBefore(t0)
	endT := S.sampleAtOrAfter(tEnd + 1)
	if endT == nil {
		endT = S.sampleAtOrAfter(tEnd)
	}
	engOK := cx.collectorsRan() && baseT != nil && endT != nil
	engReason := ""
	switch {
	case !cx.collectorsRan():
		engReason = "telemetry collectors did not run (no collectors.json)"
	case baseT == nil:
		engReason = "no engine sample at or before t0"
	case endT == nil:
		engReason = "no engine sample after t_end"
	}
	ew := map[string]any{"base_sample": iso(baseT), "end_sample": iso(endT),
		"samples": len(S.samplesIn(t0, tEnd)), "errors": len(S.errorsIn(t0, tEnd))}
	if len(S.headers) > 0 {
		ew["header"] = S.headers[0].Info
	}
	detail["engine_window"] = ew

	// ---- exclusivity
	var exclusive *bool
	exReason := ""
	nSess := int64(len(runReqs))
	var nRelay *int64
	if cx.relay != nil {
		nRelay = i64(int64(len(cx.relay.requests(t0-1, tEnd))))
	}
	if engOK {
		E := S.sumIncrease(kHTTP, *baseT, *endT, func(k string) bool { return strings.Contains(k, "method=POST") })
		eSrc := "http_requests_total{method=POST}"
		if E == nil {
			E = S.sumIncrease(kSuccess, *baseT, *endT, nil)
			eSrc = "vllm:request_success_total (undercounts: some requests are not counted there)"
		}
		run0 := 0.0
		for _, k := range []string{kRunning, kWaiting} {
			if v := S.sumValue(k, *baseT, nil); v != nil {
				run0 += *v
			}
		}
		detail["exclusive_rule"] = map[string]any{"engine_requests": iptr(E), "engine_counter": eSrc,
			"session_requests": nSess, "relay_post_requests": nRelay, "running_or_waiting_at_t0": run0}
		switch {
		case E == nil:
			exReason = "engine request counter not found in the scrape"
		case !haveSessions:
			exReason = "no session file to compare the engine request count with"
		default:
			ok := *E <= float64(nSess) && run0 == 0
			exclusive = &ok
			if !ok {
				exReason = sprintf("the engine served %.0f requests in the window, the run's sessions made %d", *E, nSess)
				if run0 != 0 {
					exReason += sprintf("; %.0f running or waiting at t0", run0)
				}
			}
		}
		B.check("requests.count", "model requests in the window: engine "+eSrc+", session.jsonl, relay POSTs",
			nv{"vllm", E}, nv{"omp", f64(float64(nSess))}, nv{"relay", fptrI(nRelay)})
	} else {
		exReason = engReason
	}
	B.src("exclusive", "rule: engine POST requests (http_requests_total) between the last sample at or before t0 "+
		"and the first at or after t_end + 1 s <= model requests starting in [t0 - 1 s, t_end] in the run's session "+
		"files, and no request running or waiting at t0")
	if exclusive == nil {
		B.why("exclusive", exReason)
	}
	engUse := engOK && exclusive != nil && *exclusive
	engNull := exReason
	if exclusive != nil && !*exclusive {
		engNull = "engine not exclusive during the run: " + exReason
	}
	if engNull == "" {
		engNull = "engine counters not usable"
	}

	// ---- requests: relay, else session.jsonl
	byID := map[string]sessRequest{}
	for _, r := range runReqs {
		if r.ResponseID != "" {
			byID[r.ResponseID] = r
		}
	}
	var items []reqItem
	reqSrc := ""
	if cx.relay != nil && len(cx.relay.events) > 0 {
		rel := cx.relay.requests(t0-1, tEnd)
		if !engUse {
			// When the engine is not exclusive, keep relay requests matched either by responseId
			// (primary turns) or by time window and output tokens to an auxiliary session entry
			// lacking a responseId (e.g. compaction:handoff, title). Unmatched foreign requests
			// on a shared relay remain excluded.
			var aux []sessRequest
			for _, r := range runReqs {
				if r.ResponseID == "" {
					aux = append(aux, r)
				}
			}
			usedAux := make([]bool, len(aux))
			var keep []relayReq
			for _, x := range rel {
				if _, ok := byID[x.ID]; ok && x.ID != "" {
					keep = append(keep, x)
					continue
				}
				matched := false
				for i, a := range aux {
					if usedAux[i] || x.TStart == nil || x.TEnd == nil || a.Start == nil || a.End == nil {
						continue
					}
					if *x.TStart > *a.End+2 || *x.TEnd < *a.Start-2 {
						continue
					}
					if a.Output != nil && (x.Usage == nil || x.Usage.CompletionTokens == nil || *x.Usage.CompletionTokens != *a.Output) {
						continue
					}
					usedAux[i] = true
					matched = true
					break
				}
				if matched {
					keep = append(keep, x)
				}
			}
			rel = keep
		}
		if len(rel) > 0 || len(runReqs) == 0 {
			reqSrc = "relay"
			for _, x := range rel {
				it := reqItem{start: x.TStart, firstToken: x.TFirstBody, end: x.TEnd, id: x.ID, dropped: x.Dropped,
					status: x.Status}
				if u := x.Usage; u != nil {
					it.promptTokens, it.cachedTokens, it.outputTokens, it.reasoningTokens = u.PromptTokens, u.CachedTokens,
						u.CompletionTokens, u.ReasoningTokens
				}
				if sr, ok := byID[x.ID]; ok {
					it.session, it.kind = sr.Session, sr.Kind
				}
				items = append(items, it)
			}
		}
	}
	if reqSrc == "" && len(sess) > 0 { // sessions read: no request in them is a measured 0
		reqSrc = "session"
		for _, r := range runReqs {
			it := reqItem{start: r.Start, firstToken: r.FirstToken, end: r.End, cachedTokens: r.CacheRead,
				outputTokens: r.Output, reasoningTokens: r.Reasoning, id: r.ResponseID, session: r.Session, kind: r.Kind}
			if r.Input != nil && r.CacheRead != nil {
				it.promptTokens = i64(*r.Input + *r.CacheRead)
			}
			if r.HasReasoningField == false && r.Output != nil {
				it.reasoningTokens = i64(0)
			}
			items = append(items, it)
		}
	}
	reqWhy := map[string]string{
		"relay":   "relay log (request start, first body byte, end; token counts from the engine's usage in the stream)",
		"session": "session.jsonl (message timestamp, ttft, completedAt, usage; agent-writable)",
	}
	var requests *Requests
	if reqSrc != "" {
		list := make([]RequestItem, 0, len(items))
		for _, x := range items {
			list = append(list, RequestItem{Start: iso(x.start), FirstToken: iso(x.firstToken), End: iso(x.end),
				PromptTokens: x.promptTokens, OutputTokens: x.outputTokens})
		}
		requests = &Requests{Count: i64(int64(len(list))), Items: list}
		B.src("requests", reqWhy[reqSrc])
		B.why("requests.items[*].start", "no start time recorded for this request")
		B.why("requests.items[*].first_token", "no first token: the request ended (or was cut) before its first body byte")
		B.why("requests.items[*].end", "the request had not ended at t_end")
		B.why("requests.items[*].prompt_tokens", "no usage reported for this request (failed, aborted or dropped)")
		B.why("requests.items[*].output_tokens", "no usage reported for this request (failed, aborted or dropped)")
	} else {
		B.why("requests", "no relay log and no session requests in the window")
	}
	var dreq []map[string]any
	for _, x := range items {
		dreq = append(dreq, map[string]any{"start": iso(x.start), "first_token": iso(x.firstToken), "end": iso(x.end),
			"prompt_tokens": x.promptTokens, "cached_tokens": x.cachedTokens, "output_tokens": x.outputTokens,
			"reasoning_tokens": x.reasoningTokens, "id": x.id, "session": x.session, "kind": x.kind,
			"dropped": x.dropped, "status": x.status})
	}
	detail["requests"] = dreq

	// ---- wall split: relay stream, else 1 s engine counter deltas, else session.jsonl
	var phases []phaseReq
	for _, x := range items {
		phases = append(phases, phaseReq{x.start, x.firstToken, x.end})
	}
	splitSrc := ""
	var ivs map[string][]interval
	switch {
	case reqSrc == "relay":
		ivs, splitSrc = intervalsFromRequests(phases, tEnd), "relay"
	case engUse:
		ivs, splitSrc = intervalsFromCounters(S, t0, tEnd), "engine-counters"
	case reqSrc == "session":
		ivs, splitSrc = intervalsFromRequests(phases, tEnd), "session"
	}
	var wallSplit *WallSplit
	var busy *Busy
	if ivs != nil && wall > 0 {
		ivs["tool"] = tools
		ticks, bz, bounds := classifyB(t0, tEnd, ivs, TickS)
		ex := exactSplit(t0, tEnd, ivs)
		wallSplit = &WallSplit{f64(r3(ticks["prefill"])), f64(r3(ticks["decode"])), f64(r3(ticks["tool"])), f64(r3(ticks["idle"]))}
		busy = &Busy{f64(r3(bz["prefill"])), f64(r3(bz["decode"])), f64(r3(bz["tool"]))}
		res := map[string]string{
			"relay":           "request phases from the relay stream (ms timestamps; the first SSE body byte ends prefill)",
			"engine-counters": "request phases from 1 s engine counter deltas (1 s resolution; no relay log)",
			"session":         "request phases from session.jsonl (ms timestamps; omp's ttft ends prefill; agent-writable; no relay log and engine not exclusive)",
		}
		B.src("wall_split_s", "split_version 1: 100 ms ticks, class at the tick centre, priority decode > prefill > "+
			"tool > idle, last tick partial so the four sum to wall_s; "+res[splitSrc]+"; tool from session.jsonl "+
			"(tool_execution_start to toolResult); the engine exposes no per-request timing")
		B.src("busy_s", "union per class without priority, same intervals as wall_split_s")
		sum := ticks["prefill"] + ticks["decode"] + ticks["tool"] + ticks["idle"]
		B.check("wall_split_s.sum", "the four classes sum to wall_s", nv{"ticks", &sum}, nv{"wall_s", &wall})
		for _, k := range []string{"prefill", "decode", "tool", "idle"} {
			B.checkTol("wall_split_s."+k, "100 ms tick split vs the same split computed without ticks; each class "+
				"change moves a class by at most half a tick", TickS/2*float64(bounds[k]),
				nv{"ticks", f64(ticks[k])}, nv{"exact", f64(ex[k])})
		}
		exR := map[string]float64{}
		for k, v := range ex {
			exR[k] = r3(v)
		}
		detail["split"] = map[string]any{"source": splitSrc, "tick_s": TickS, "exact_s": exR}
		if splitSrc != "engine-counters" && engUse {
			alt := intervalsFromCounters(S, t0, tEnd)
			altBusy := length(merge(clip(alt["decode"], t0, tEnd)))
			nDec := len(merge(clip(ivs["decode"], t0, tEnd)))
			B.checkTol("busy_s.decode", "decode time vs seconds in which the engine generation counter rose (1 s "+
				"resolution: each decode stretch may gain or lose up to 1 s at each end)", 2*float64(nDec),
				nv{splitSrc, f64(bz["decode"])}, nv{"vllm", &altBusy})
		}
		if splitSrc != "session" && len(runReqs) > 0 {
			var sp []phaseReq
			for _, r := range runReqs {
				sp = append(sp, phaseReq{r.Start, r.FirstToken, r.End})
			}
			_, sb := classify(t0, tEnd, intervalsFromRequests(sp, tEnd), TickS)
			B.checkTol("busy_s.decode", "decode time vs the same from session.jsonl timing (omp's own report; "+
				"omp times each request from its side of the relay)", 0.05*float64(len(sp)),
				nv{splitSrc, f64(bz["decode"])}, nv{"omp", f64(sb["decode"])})
		}
	} else {
		why := "no request timing: no relay log, no exclusive engine samples, no session requests in the window"
		if wall <= 0 {
			why = "wall_s <= 0"
		}
		B.why("wall_split_s", why)
		B.why("busy_s", why)
		B.why("split_version", "no split computed")
	}

	// ---- tokens
	sesTot := totals(runReqs)
	var dPrompt, dCached, dComputed, dGen, dIter *float64
	if engUse {
		dPrompt = S.increase(kPrompt, *baseT, *endT)
		dCached = S.increase(kCached, *baseT, *endT)
		dComputed = S.increase(kComputed, *baseT, *endT)
		if dComputed == nil && dPrompt != nil && dCached != nil {
			dComputed = f64(*dPrompt - *dCached)
		}
		dGen = S.increase(kGen, *baseT, *endT)
		dIter = S.increase(kIter, *baseT, *endT)
	}
	tok := &Tokens{}
	sessVal := func(v int64) *float64 {
		if !haveSessions || (!sesTot.usageSeen && sesTot.Requests > 0) { // read, no request: a measured 0
			return nil
		}
		return f64(float64(v))
	}
	for _, f := range []struct {
		field  string
		dst    **int64
		eng    *float64
		engKey string
		ses    *float64
	}{
		{"input", &tok.Input, dComputed, kComputed, sessVal(sesTot.Input)},
		{"cache_read", &tok.CacheRead, dCached, kCached, sessVal(sesTot.CacheRead)},
		{"output", &tok.Output, dGen, kGen, sessVal(sesTot.Output)},
	} {
		switch {
		case f.eng != nil:
			*f.dst = iptr(f.eng)
			B.src("tokens."+f.field, "vllm ("+f.engKey+" increase over the window); session.jsonl as cross-check")
			B.check("tokens."+f.field, "engine counter vs session.jsonl usage; the engine wins", nv{"vllm", f.eng}, nv{"omp", f.ses})
		case f.ses != nil:
			*f.dst = iptr(f.ses)
			note := "omp session.jsonl usage (main and subagent sessions)"
			if !engOK {
				note += "; no engine samples"
			} else if !engUse {
				note += "; engine values not used: " + engNull
			}
			B.src("tokens."+f.field, note)
		default:
			B.why("tokens."+f.field, engNull+"; and no session usage")
		}
	}
	anyCacheWrite := false
	for _, r := range runReqs {
		if r.CacheWrite != nil && *r.CacheWrite > 0 {
			anyCacheWrite = true
		}
	}
	if haveSessions && anyCacheWrite {
		tok.CacheWrite = i64(sesTot.CacheWrite)
		B.src("tokens.cache_write", "omp session.jsonl usage")
	} else {
		B.why("tokens.cache_write", "not reported: the OpenAI-compatible API has no cache-write count (omp records 0 "+
			"for every request); vLLM's prefix cache stores computed blocks implicitly")
	}
	relayReason := reqSrc == "relay" && len(items) > 0
	var relaySum int64
	for _, x := range items {
		if x.reasoningTokens == nil {
			relayReason = false
			break
		}
		relaySum += *x.reasoningTokens
	}
	switch {
	case relayReason:
		tok.Reasoning = i64(relaySum)
		B.src("tokens.reasoning", "vllm usage.completion_tokens_details.reasoning_tokens per request, read at the relay")
		B.check("tokens.reasoning", "engine usage at the relay vs session.jsonl reasoningTokens",
			nv{"vllm", f64(float64(relaySum))}, nv{"omp", fptrI(sesTot.Reasoning)})
	case sesTot.Reasoning != nil:
		tok.Reasoning = sesTot.Reasoning
		B.src("tokens.reasoning", "omp session.jsonl usage.reasoningTokens (an absent field on a message counts 0)")
	default:
		B.why("tokens.reasoning", "no request in the window reported reasoning tokens")
	}
	tok.PrefillComputed, tok.PrefillCached = iptr(dComputed), iptr(dCached)
	B.src("tokens.prefill_computed", "vllm "+kComputed+" increase over the window")
	B.src("tokens.prefill_cached", "vllm "+kCached+" increase over the window")
	B.why("tokens.prefill_computed", engNull)
	B.why("tokens.prefill_cached", engNull)
	if dIter != nil && dGen != nil && dComputed != nil {
		B.check("tokens.prefill_computed", "computed prompt tokens vs all scheduled prefill tokens "+
			"(iteration_tokens_total_sum - generation); a difference is prefill recomputed after preemption",
			nv{"vllm", dComputed}, nv{"vllm_iteration", f64(*dIter - *dGen)})
	}
	if reqSrc == "relay" && engUse && len(items) > 0 {
		var rp, ro float64
		complete := true
		for _, x := range items {
			if x.promptTokens == nil || x.outputTokens == nil {
				complete = false
				break
			}
			rp += float64(*x.promptTokens)
			ro += float64(*x.outputTokens)
		}
		if complete {
			B.check("tokens.prompt_total", "engine prompt counter vs per-request usage seen at the relay", nv{"vllm", dPrompt}, nv{"relay", &rp})
			B.check("tokens.output_total", "engine generation counter vs per-request usage seen at the relay", nv{"vllm", dGen}, nv{"relay", &ro})
		}
	}
	var cacheHit *float64
	if tok.PrefillComputed != nil && tok.PrefillCached != nil {
		if den := *tok.PrefillComputed + *tok.PrefillCached; den > 0 {
			cacheHit = f64(round(float64(*tok.PrefillCached)/float64(den), 6))
		} else {
			B.why("cache_hit_rate", "no prompt tokens in the window")
		}
	}
	B.why("cache_hit_rate", engNull)
	B.src("cache_hit_rate", "prefill_cached / (prefill_cached + prefill_computed), vllm")

	// ---- turns (assistant messages)
	relayByID := map[string]reqItem{}
	if reqSrc == "relay" {
		for _, x := range items {
			if x.id != "" {
				relayByID[x.id] = x
			}
		}
	}
	turnItems := []TurnItem{}
	var ttfts, decs []float64
	for _, r := range runReqs {
		if r.Kind != "assistant" {
			continue
		}
		st, ft, en := r.Start, r.FirstToken, r.End
		var pt, ct, out *int64
		if r.Input != nil && r.CacheRead != nil {
			pt = i64(*r.Input + *r.CacheRead)
		}
		ct, out = r.CacheRead, r.Output
		if x, ok := relayByID[r.ResponseID]; ok && r.ResponseID != "" {
			st, ft, en, pt, ct, out = x.start, x.firstToken, x.end, x.promptTokens, x.cachedTokens, x.outputTokens
		}
		ti := TurnItem{PrefillCached: ct}
		if st != nil && ft != nil {
			ti.TTFTS = f64(r3(*ft - *st))
			ttfts = append(ttfts, *ti.TTFTS)
		}
		if pt != nil && ct != nil {
			ti.PrefillComputed = i64(*pt - *ct)
		}
		if out != nil && en != nil && ft != nil && *en-*ft > 0.05 {
			ti.DecodeTokS = f64(round(float64(*out)/(*en-*ft), 2))
			decs = append(decs, *ti.DecodeTokS)
		}
		turnItems = append(turnItems, ti)
	}
	var turns *Turns
	if haveSessions {
		turns = &Turns{Count: i64(int64(len(turnItems))), Items: turnItems}
		B.src("turns", "assistant messages in session.jsonl; timing and tokens from the relay record with the same "+
			"response id when there is one, else from session.jsonl")
		B.why("turns.items[*].ttft_s", "no first token recorded for this turn")
		B.why("turns.items[*].decode_tok_s", "no first token, no output count, or a decode phase under 50 ms")
		B.why("turns.items[*].prefill_computed", "no usage reported for this turn")
		B.why("turns.items[*].prefill_cached", "no usage reported for this turn")
	} else {
		B.why("turns", "no session file")
	}
	detail["turns_summary"] = map[string]any{"ttft_s_p50": percentile(ttfts, 50), "ttft_s_max": percentile(ttfts, 100),
		"decode_tok_s_p50": percentile(decs, 50)}

	// ---- peak context
	var peak *int64
	for _, x := range items {
		if x.promptTokens != nil && (peak == nil || *x.promptTokens > *peak) {
			peak = i64(*x.promptTokens)
		}
	}
	B.why("peak_context_tokens", "no request reported its prompt size")
	if reqSrc != "" {
		B.src("peak_context_tokens", "largest prompt_tokens of any request, "+reqWhy[reqSrc])
	}

	// ---- events from sessions
	var compactions *Counted
	var subagents *Subagents
	if haveSessions {
		var ts []float64
		for _, s := range sess {
			for _, cp := range s.Compactions {
				if inWindow(cp.T, t0, tEnd, 0, 0) {
					ts = append(ts, *cp.T)
				}
			}
		}
		sort.Float64s(ts)
		stamps := []string{}
		for _, t := range ts {
			stamps = append(stamps, isoS(t))
		}
		compactions = &Counted{Count: i64(int64(len(ts))), Timestamps: stamps}
		subs := []SubagentItem{}
		for _, s := range sess {
			if s.Kind != "subagent" {
				continue
			}
			var rq []sessRequest
			for _, r := range s.Requests {
				if inWindow(r.Start, t0, tEnd, 1, 0) {
					rq = append(rq, r)
				}
			}
			if len(rq) == 0 && !inWindow(s.FirstT, t0, tEnd, 0, 0) {
				continue
			}
			tt := totals(rq)
			it := SubagentItem{Start: iso(s.FirstT), End: iso(s.LastT),
				Tokens: i64(tt.Input + tt.CacheRead + tt.CacheWrite + tt.Output)}
			if s.Role != "" {
				it.Role = ptr(s.Role)
			}
			subs = append(subs, it)
		}
		subagents = &Subagents{Count: i64(int64(len(subs))), Items: subs}
	} else {
		B.why("compactions", "no session file")
		B.why("subagents", "no session file")
	}
	B.src("compactions", "compaction entries in session.jsonl (main and subagent sessions) in [t0, t_end]")
	B.src("subagents", "subagent sessions next to the main session (<session>/<AgentId>.jsonl, nested); role from "+
		"session_init.agent; tokens = input + cache_read + cache_write + output; advisor transcripts not counted")
	B.why("subagents.items[*].role", "the subagent session has no session_init entry")
	B.why("subagents.items[*].start", "the subagent session has no timestamps")
	B.why("subagents.items[*].end", "the subagent session has no timestamps")

	// ---- engine events
	var preempt *float64
	var kv *float64
	if engUse {
		preempt = S.increase(kPreempt, *baseT, *endT)
		kv = S.maxIn(kKV, *baseT, *endT)
	}
	B.why("preemptions", engNull)
	B.src("preemptions", "vllm "+kPreempt+" increase over the window")
	B.why("kv_peak_fraction", engNull)
	B.src("kv_peak_fraction", "vllm "+kKV+" (a 0-1 fraction), max of the 1 s samples; a spike shorter than 1 s can be missed")

	var restarts *Counted
	var oom *int64
	var hostOK bool
	if cx.collectorsRan() {
		rs := cx.detectRestarts(t0, tEnd)
		stamps := []string{}
		var dr []map[string]any
		for _, e := range rs {
			stamps = append(stamps, isoS(e.t))
			dr = append(dr, map[string]any{"t": isoS(e.t), "why": e.text})
		}
		restarts = &Counted{Count: i64(int64(len(rs))), Timestamps: stamps}
		detail["engine_restarts"] = dr
		ooms, ok := cx.detectOOM(t0, tEnd)
		hostOK = ok
		oom = i64(int64(len(ooms)))
		var do []map[string]any
		for _, e := range ooms {
			do = append(do, map[string]any{"t": isoS(e.t), "why": e.text})
		}
		detail["oom_events"] = do
	} else {
		B.why("engine_restarts", "telemetry collectors did not run (no collectors.json)")
		B.why("oom_events", "telemetry collectors did not run (no collectors.json)")
	}
	B.src("engine_restarts", "process_start_time_seconds changes in the 1 s scrape, engine start lines in the live "+
		"engine log, systemd "+cx.cfg.EngineUnit+" InvocationID/ExecMainPID at start and stop (merged within 120 s)")
	hostNote := ""
	if !hostOK {
		hostNote = " (not readable this run)"
	}
	B.src("oom_events", "engine log (CUDA OOM), systemd unit Result=oom-kill, build-host kernel log (journalctl -k)"+
		hostNote+"; the inference host's kernel log is not readable from the container (dmesg_restrict=1)")
	var relayDrops *int64
	if cx.relay != nil {
		drops := cx.relay.of("drop", t0, tEnd)
		relayDrops = i64(int64(len(drops)))
		var dd []json.RawMessage
		for _, e := range drops {
			dd = append(dd, e.raw)
		}
		detail["relay"] = map[string]any{"source": cx.relaySource, "drops": dd,
			"aborts": len(cx.relay.of("abort", t0, tEnd)), "connections_opened": len(cx.relay.of("open", t0, tEnd)),
			"relay_starts": len(cx.relay.of("relay_start", t0, tEnd))}
		B.src("relay_drops", "relay log: connections of any client closed with a response in flight by the server, "+
			"pump or relay side in [t0, t_end] (client aborts are not drops)")
	} else {
		B.why("relay_drops", cx.relayNote)
		B.src("relay_drops", "relay log")
	}

	// ---- energy
	energy := cx.energy(t0, tEnd, exclusive, exReason, B, detail)

	// ---- engine log excerpt
	cx.excerpt(t0, tEnd, detail)

	block := &Block{WallSplitS: wallSplit, BusyS: busy, Tokens: tok, CacheHitRate: cacheHit, Requests: requests,
		Turns: turns, PeakContextTokens: peak, Compactions: compactions, Subagents: subagents,
		Preemptions: iptr(preempt), KVPeakFraction: rptr(kv, 6), EngineRestarts: restarts, OOMEvents: oom,
		RelayDrops: relayDrops, Energy: energy, Exclusive: exclusive}
	if wallSplit != nil {
		block.SplitVersion = ptr(SplitVersion)
	}
	block.Sources = B.sources
	block.CrossChecks = B.checks
	if block.CrossChecks == nil {
		block.CrossChecks = []CrossCheck{}
	}
	bj, _ := json.Marshal(block)
	missing := B.missing(bj)
	if missing == nil {
		missing = []Missing{}
	}
	detail["missing"] = missing
	return block, missing, detail, ssum
}

func (c *ctx) energy(t0, tEnd float64, exclusive *bool, exReason string, B *builder, detail map[string]any) *Energy {
	e := &Energy{Scope: ptr(EnergyScope)}
	B.src("energy", sprintf("nvidia-smi power.draw sampled every %d ms on the inference host", c.cfg.GPUEveryMS))
	B.src("energy.scope", "fixed text: card energy only")
	if c.baseline != nil && len(c.baseline.Cards) > 0 {
		for _, cd := range c.baseline.Cards {
			e.IdleW = append(e.IdleW, IdleW{Index: cd.Index, W: cd.MeanW})
		}
		note := ""
		if !c.baseline.Idle {
			note = " (NOT idle: utilisation or engine activity seen)"
		}
		B.src("energy.idle_w", sprintf("baseline.json: mean power.draw per card over %.0f s at the start of Prepare, "+
			"engine loaded and idle%s", c.baseline.DurationS, note))
		B.why("energy.idle_w[*].w", "no power samples for this card during the baseline")
	} else {
		B.why("energy.idle_w", "no baseline.json (Baseline was not run)")
	}
	if len(c.cards) == 0 {
		reason := "no GPU samples (nvidia-smi.csv missing or empty)"
		if !c.collectorsRan() {
			reason = "telemetry collectors did not run (no collectors.json)"
		}
		B.why("energy.card_j", reason)
		B.why("energy.card_kwh", reason)
		return e
	}
	var per []PerCard
	var reasons []string
	total := f64(0)
	info := map[string]energyInfo{}
	for _, idx := range sortedCards(c.cards) {
		j, inf, why := integrate(powerPoints(c.cards[idx]), t0, tEnd)
		if j == nil {
			reasons = append(reasons, sprintf("card %d: %s", idx, why))
			per = append(per, PerCard{Index: idx})
			total = nil
			continue
		}
		per = append(per, PerCard{Index: idx, J: f64(round(*j, 1))})
		info[sprintf("%d", idx)] = inf
		if total != nil {
			*total += *j
		}
	}
	if exclusive == nil || !*exclusive {
		reason := "engine exclusivity not established (" + exReason + "): card energy cannot be attributed to the run"
		if exclusive != nil {
			reason = "engine not exclusive during the run (" + exReason + "): card energy includes another workload"
		}
		B.why("energy.card_j", reason)
		B.why("energy.card_kwh", reason)
		detail["energy_if_exclusive"] = map[string]any{"per_card": per, "total_j": rptr(total, 1)}
		return e
	}
	all := strings.Join(reasons, "; ")
	B.why("energy.card_j.per_card[*].j", all)
	B.why("energy.card_j.total", all)
	B.why("energy.card_kwh", all)
	B.src("energy.card_j", "trapezoid integral of power.draw per card over t0..t_end (edges interpolated)")
	B.src("energy.card_kwh", "energy.card_j.total / 3.6e6")
	e.CardJ = &CardJ{Total: rptr(total, 1), PerCard: per}
	if total != nil {
		e.CardKWh = f64(round(*total/3.6e6, 9))
		if len(e.IdleW) > 0 {
			idleSum, ok := 0.0, true
			for _, w := range e.IdleW {
				if w.W == nil {
					ok = false
					break
				}
				idleSum += *w.W
			}
			if ok {
				detail["energy"] = map[string]any{"above_idle_j": round(*total-idleSum*(tEnd-t0), 1), "samples": info}
			}
		}
	}
	return e
}

func (c *ctx) excerpt(t0, tEnd float64, detail map[string]any) {
	st := c.engineStream(yearOf(t0))
	if st == nil {
		detail["engine_log"] = "no " + ArtifactEngineStream
		return
	}
	lines := st.window(t0-enginePreS, tEnd+graceS)
	f, err := os.Create(filepath.Join(c.runDir, ArtifactEngineLog))
	if err != nil {
		detail["engine_log"] = errText(err)
		return
	}
	w := bufio.NewWriter(f)
	w.WriteString(sprintf("# engine log %s, %s - 120 s to t_end + 5 s; prefix = host receive time ('~' = backlog "+
		"line, time from the last vLLM timestamp)\n", c.cfg.EngineLog, isoS(t0)))
	for _, ln := range lines {
		mark := " "
		if ln.src == "backlog" {
			mark = "~"
		}
		w.WriteString(mark + isoS(*ln.t) + " " + ln.text + "\n")
	}
	w.Flush()
	f.Close()
	detail["engine_log"] = map[string]any{"lines": len(lines), "live_from": iso(st.meta("##lmark live", false)),
		"stream_end": iso(st.meta("##lmark stream-end", true))}
}
