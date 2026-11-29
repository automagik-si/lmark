package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"automagik.si/lmark/internal/endstate"
	"automagik.si/lmark/internal/hc"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/serving"
	"automagik.si/lmark/internal/session"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/telemetry"
	"automagik.si/lmark/internal/validate"
)

// RunOptions are the options of `lmark run`.
type RunOptions struct {
	RecordCapture  bool
	IntegrityAudit bool
	Delivery       string // "initial-message" (path A, default) or "hc-send-notes-off" (path B)
	// TestSigstop stops the agent's processes once the prompt has arrived (watchdog test, hidden flag).
	TestSigstop bool
	// TestRelayDrop SIGTERMs the run's own relay once the run's first request is in flight (infra-fail test,
	// hidden flag). The shared relay is never touched.
	TestRelayDrop  bool
	Guards         []string
	AppGate        bool
	HiddenFixtures string
}

func execOut(timeout time.Duration, argv ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output()
	return strings.TrimSpace(string(out)), err
}

func runHC(timeout time.Duration, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, hc.Bin, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// procs maps pid -> (ppid, cmdline) for every visible process.
func procs() map[int]struct {
	ppid int
	cmd  string
} {
	out := map[int]struct {
		ppid int
		cmd  string
	}{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		st, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(st)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:])
		if len(f) < 2 {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		cl, _ := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		out[pid] = struct {
			ppid int
			cmd  string
		}{ppid, string(bytes.ReplaceAll(cl, []byte{0}, []byte{' '}))}
	}
	return out
}

// jailProcesses lists the bwrap processes of a jail (their argv names the jail root) and all their descendants.
func jailProcesses(root string) []int {
	ps := procs()
	in := map[int]bool{}
	for pid, p := range ps {
		if strings.HasPrefix(p.cmd, "bwrap ") && strings.Contains(p.cmd, " "+root+"/") {
			in[pid] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for pid, p := range ps {
			if !in[pid] && in[p.ppid] {
				in[pid] = true
				changed = true
			}
		}
	}
	var out []int
	for pid := range in {
		out = append(out, pid)
	}
	sort.Ints(out)
	return out
}

// killJail SIGKILLs every process of a jail (last resort after hc kill).
func killJail(root string) int {
	n := 0
	for _, pid := range jailProcesses(root) {
		if syscall.Kill(pid, syscall.SIGKILL) == nil {
			n++
		}
	}
	return n
}

// stopAgent SIGSTOPs the omp (or null agent) processes inside a jail; bwrap itself keeps running.
func stopAgent(root string) []string {
	ps := procs()
	var out []string
	for _, pid := range jailProcesses(root) {
		c := ps[pid].cmd
		if strings.HasPrefix(c, "bwrap ") {
			continue
		}
		if syscall.Kill(pid, syscall.SIGSTOP) == nil {
			if len(c) > 60 {
				c = c[:60]
			}
			out = append(out, fmt.Sprintf("SIGSTOP %d %s", pid, c))
		}
	}
	return out
}

// BackgroundJobs is the number of running daemon-supervised jobs of the run's omp
// (`omp --profile bench ps --all --json` in a sibling jail); -1 when unknown.
func BackgroundJobs(st *State) int {
	out, _, err := st.Jail().Exec([]string{jail.OmpIn, "--profile", jail.ProfileArg, "ps", "--all", "--json"}, time.Minute)
	if err != nil {
		return -1
	}
	var data any
	if json.Unmarshal(out, &data) != nil {
		return -1
	}
	var units []any
	switch d := data.(type) {
	case []any:
		units = d
	case map[string]any:
		for _, k := range []string{"units", "processes", "jobs"} {
			if l, ok := d[k].([]any); ok {
				units = l
				break
			}
		}
	}
	n := 0
	for _, u := range units {
		m, _ := u.(map[string]any)
		s := strings.ToLower(fmt.Sprint(m["state"], m["status"]))
		if strings.Contains(s, "running") || strings.Contains(s, "starting") || strings.Contains(s, "active") {
			n++
		}
	}
	return n
}

type progress struct {
	mu         sync.Mutex
	last       time.Time
	source     string
	longest    float64
	sources    map[string]bool
	engine     [2]float64
	engineOK   bool
	maxRunning float64
}

func (p *progress) mark(at time.Time, src string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if at.After(p.last) {
		if g := at.Sub(p.last).Seconds(); g > p.longest {
			p.longest = g
		}
		p.last, p.source = at, src
	}
	p.sources[src] = true
}

func (p *progress) lastAt() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last
}

func (p *progress) seeRunning(n float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n > p.maxRunning {
		p.maxRunning = n
	}
}

// ProgressCounters are the telemetry counters whose rise is progress; ProgressRunning >= 1 is progress as well
// (this vLLM build moves no token counter during a long prefill). Lead, 2026-11-28.
var ProgressCounters = []string{"engine_prompt_tokens", "engine_generation_tokens", "relay_bytes", "engine_kv_rise_ppm"}

// ProgressRunning is the engine's running-request gauge in TelemetryRun.Progress.
const ProgressRunning = "engine_requests_running"

// TelemetryProgress compares a Progress snapshot with the previous values (updated in place). It returns the keys
// that show progress, whether the telemetry gave any value at all, and the running-request gauge. On the first
// snapshot counters only set the baseline.
func TelemetryProgress(snap map[string]*int64, prev map[string]int64, first bool) ([]string, bool, float64) {
	var moved []string
	live := false
	for _, k := range ProgressCounters {
		v := snap[k]
		if v == nil {
			continue
		}
		live = true
		if old, ok := prev[k]; ok && !first && *v > old {
			moved = append(moved, k)
		}
		prev[k] = *v
	}
	var running float64
	if v := snap[ProgressRunning]; v != nil {
		live = true
		running = float64(*v)
		if *v >= 1 {
			moved = append(moved, ProgressRunning)
		}
	}
	return moved, live, running
}

// Run delivers the prompt, waits for the end and classifies it (RFC-0003 sections 5-9).
func (r *Runner) Run(runID string, o RunOptions) error {
	dir := RunDir(runID)
	st, err := LoadState(dir)
	if err != nil {
		return err
	}
	r.Log = &Logger{path: filepath.Join(dir, "artifacts/logs/runner.log")}
	if st.Phase != "prepared" {
		return fmt.Errorf("run %s is in phase %s, not prepared", runID, st.Phase)
	}
	if o.RecordCapture && !st.RecordCapture {
		return errors.New("--record must be enabled in lmark prepare to capture warm-up traffic")
	}
	if st.RecordCapture {
		if err := r.checkCaptureLocations(dir, st, o.HiddenFixtures); err != nil {
			return err
		}
	}
	sys, err := LoadSystem(r.Repo, st.SystemID)
	if err != nil {
		return err
	}
	promptBytes, err := os.ReadFile(filepath.Join(r.Repo, "tasks", st.Task, "PROMPT.md"))
	if err != nil {
		return err
	}
	prompt := string(promptBytes)
	srcSum := sha256.Sum256(promptBytes)
	srcSHA := hex.EncodeToString(srcSum[:])
	name := "lm-" + st.UID
	if err := lmarkLive(name); err != nil {
		return err
	}
	if st.Relay == nil || !st.Relay.Alive() || o.IntegrityAudit && !st.Relay.AuditModels || st.RecordCapture != st.Relay.RecordCapture {
		port := 0
		if st.Relay != nil {
			port = st.Relay.Port // the jailed models.yml points at this port
			st.Relay.Stop()
			if err := writeJSON(filepath.Join(dir, priorRelayPath), st.Relay); err != nil {
				return err
			}
		}
		rr, err := startRelay(dir, port, sys.IsNull(), o.IntegrityAudit, st.captureRun())
		if err != nil {
			return fmt.Errorf("run relay: %w", err)
		}
		st.CaptureRelayRestarted = st.RecordCapture
		reason := "the run relay was not running at lmark run; started again"
		if o.IntegrityAudit {
			reason = "restarted the run relay with answering-model audit enabled"
		}
		st.Errors = append(st.Errors, fmt.Sprintf("%s (pid %d, port %d)", reason, rr.PID, rr.Port))
		st.Relay = rr
	}
	UseRelay(st.Relay)
	defer func() {
		if st.Relay != nil && st.Relay.StoppedAt.IsZero() {
			st.Relay.Stop()
			_ = st.Save(dir)
		}
	}()
	guards := o.Guards
	if guards == nil {
		guards = st.Guards
	}
	undo := abortOnSignal(dir, st.Relay, "run-aborted", "lmark run interrupted while waiting for the guards (before t0)")
	waits, err := WaitGuards(guards, r.Log)
	undo()
	st.GuardWaits = append(st.GuardWaits, waits...)
	if err != nil {
		return err
	}
	if sys.ID == canarySystem && !o.IntegrityAudit {
		return fmt.Errorf("%s requires --integrity-audit", sys.ID)
	}
	if !sys.IsNull() {
		f, err := CheckExclusive(name)
		if err != nil {
			return err
		}
		st.ForeignStart = f
	}
	j := st.Jail()
	sessHost := filepath.Join(j.Home(), "sessions")
	if err := os.MkdirAll(sessHost, 0o755); err != nil {
		return err
	}
	w, err := NewWatcher(map[string]string{sessHost: "session", j.Work(): "workspace"})
	if err != nil {
		return err
	}
	defer w.Close()

	st.Phase = "running"
	if st.Labels == nil {
		st.Labels = map[string]string{}
	}
	if !sys.IsNull() {
		st.EngineAtStart = engineSnapshot()
	}
	var tr TelemetryRun = noopRun{}
	if !sys.IsNull() {
		if x, err := r.tel(dir, st).Start(dir, runID); err != nil {
			st.Errors = append(st.Errors, "telemetry start: "+err.Error())
		} else if x != nil {
			tr = x
		}
	}
	if o.Delivery == "" {
		o.Delivery = "initial-message"
	}
	st.Delivery = o.Delivery
	var msg *string
	if o.Delivery == "initial-message" {
		msg = &prompt
	}
	inner := AgentArgv(sys, SessionDirIn, msg)
	st.ArgvExact = inner
	st.Argv = append([]string{}, inner...)
	if msg != nil {
		st.Argv[len(st.Argv)-1] = PromptPlaceholder
	}
	if o.TestSigstop {
		st.TestActions = append(st.TestActions, "test-sigstop requested")
	}
	st.TDeliveryRunner = TS{time.Now()}
	sandboxStatus, err := filepath.Abs(filepath.Join(dir, sandboxStatusPath))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(sandboxStatus), 0o755); err != nil {
		return err
	}
	// The shell becomes bwrap, preserving the PTY and the top-level wait status.
	// bwrap owns the status fd and closes it before executing the agent.
	argv := append([]string{"/bin/sh", "-c", `exec "$@" 3>"$0"`, sandboxStatus, "bwrap", "--json-status-fd", "3"}, j.Argv(inner)[1:]...)
	var finishAudit func() error
	if o.IntegrityAudit {
		argv, finishAudit, err = prepareAudit(dir, st, j, inner, sandboxStatus)
		if err != nil {
			return err
		}
		defer finishAudit()
		st.Labels["integrity_audit"] = "strace/1"
	}
	var shadows *record.Shadows
	var starter, starterHash string
	if st.RecordCapture {
		manifest, _, err := taskmanifest.Load(r.Repo, st.Task)
		if err != nil {
			return err
		}
		starter = filepath.Join(r.Repo, "tasks", st.Task, "starter")
		starterHash, _ = manifest["starter_tree_sha256"].(string)
		shadows, err = record.NewShadows(dir, j.Work(), sessHost)
		if err != nil {
			return err
		}
		defer shadows.Abort()
		if o.Delivery != "hc-send-notes-off" {
			shadows.Baseline(starter, starterHash)
			st.TDeliveryRunner = TS{shadows.Delivery(st.TPrepareEnd.Time)}
		}
	}
	a, err := hc.RunBG(name, "lmark="+runID, j.Root, argv)
	if err != nil {
		st.Phase = "run-failed"
		st.Errors = append(st.Errors, "launch: "+err.Error())
		_ = st.Save(dir)
		return err
	}
	t := a.Str("address")
	st.Terminal = &Terminal{Name: name, Address: t}
	dropped := make(chan string, 1)
	if o.TestRelayDrop {
		st.TestActions = append(st.TestActions, "test-relay-drop requested")
		go relayDrop(tr, st.Relay.PID, dropped)
	}
	_ = st.Save(dir)
	r.Log.Printf("run %s: started %s (%s), delivery %s", runID, name, t, o.Delivery)

	runnerInfra := ""
	var turn0 int64
	if o.Delivery == "hc-send-notes-off" {
		var g hc.Answer
		deadline := time.Now().Add(WarmupLimit)
		for time.Now().Before(deadline) {
			_, _ = hc.WaitQuiet(t, 5)
			g, _ = hc.Get(t)
			if s := endstate.TerminalState(g); s == "idle" || s == "done" || !g.Live() {
				break
			}
		}
		turn0, _ = g.Int("turn")
		if hc.NotesSetting() != "off" {
			st.Errors = append(st.Errors, "path B: herdr notes are on (global setting), the message carries a wrapper")
		}
		st.TDeliveryRunner = TS{time.Now()}
		if shadows != nil {
			shadows.Baseline(starter, starterHash)
			st.TDeliveryRunner = TS{shadows.Delivery(st.TPrepareEnd.Time)}
		}
		sr, err := hc.SendIfIdle(t, prompt, true)
		st.SendResult = sr
		if err != nil {
			runnerInfra = "prompt-not-delivered: hc send failed: " + err.Error()
		}
	}
	var firstText string
	var t0 time.Time
	found := false
	if runnerInfra == "" {
		found = w.WaitFor(func() bool {
			firstText, t0, found = session.FirstUserMessage(session.Find(sessHost).Main)
			return found
		}, DeliveryWait)
	}
	if runnerInfra == "" && !found {
		runnerInfra = fmt.Sprintf("prompt-not-delivered: no user message in session.jsonl within %.0f s", DeliveryWait.Seconds())
	} else if found {
		ds := sha256.Sum256([]byte(firstText))
		st.DeliveredSHA256 = hex.EncodeToString(ds[:])
		n := int64(len(firstText))
		st.DeliveredBytes = &n
		match := st.DeliveredSHA256 == srcSHA
		st.PromptMatch = &match
		wr := strings.Contains(firstText, "<hc from=")
		st.WrapperSeen = &wr
		st.T0 = TS{t0}
		if !match {
			runnerInfra = "prompt-mismatch: the first user message differs from PROMPT.md"
			r.Log.Printf("prompt MISMATCH: stopping the agent")
			_, _ = hc.Interrupt(t)
		}
	}
	_ = st.Save(dir)
	if shadows != nil {
		shadows.Start(st.TDeliveryRunner.Time, t0)
	}
	if found {
		r.Log.Printf("t0 %s (%.2f s after delivery), prompt match %v", ISO(t0), t0.Sub(st.TDeliveryRunner.Time).Seconds(),
			*st.PromptMatch)
	}
	if o.TestSigstop && runnerInfra == "" {
		acts := stopAgent(st.JailRoot)
		st.TestActions = append(st.TestActions, acts...)
		r.Log.Printf("test-sigstop: %s", strings.Join(acts, "; "))
	}

	window := time.Duration(st.StallWindowS * float64(time.Second))
	start := time.Now()
	if !t0.IsZero() {
		start = t0
	}
	p := &progress{last: start, source: "t0", sources: map[string]bool{}}
	// Telemetry progress is sampled every second, so a stall's t_end is the last rise to within a second.
	var telLive atomic.Bool
	stopSampler := make(chan struct{})
	samplerDone := make(chan struct{})
	go func() {
		defer close(samplerDone)
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		prev := map[string]int64{}
		first := true
		for {
			select {
			case <-stopSampler:
				return
			case now := <-tk.C:
				snap := tr.Progress()
				moved, live, running := TelemetryProgress(snap, prev, first)
				first = false
				telLive.Store(live)
				for _, k := range moved {
					p.mark(now, "telemetry."+k)
				}
				p.seeRunning(running)
			}
		}
	}()
	useEngine := func() bool { return !sys.IsNull() && !telLive.Load() }
	if !sys.IsNull() {
		if c := serving.EngineCounters(10 * time.Second); c != nil {
			p.engine = [2]float64{c["vllm:generation_tokens_total"], c["vllm:prompt_tokens_total"]}
			p.engineOK = true
		}
	}
	turnsAt := map[string]int64{}
	for _, f := range st.ForeignStart {
		turnsAt[f.Address] = f.Turn
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)
	observed := ""
	var firedAt time.Time
	var exitCode *int64
	var finishedMS int64
	pending := -2
	g, _ := hc.Get(t)
	for runnerInfra == "" {
		select {
		case sig := <-interrupted:
			runnerInfra = "runner interrupted by " + sig.String() + " during the run"
			r.Log.Printf("%s: ending the run", runnerInfra)
			continue
		default:
		}
		left := window - time.Since(p.lastAt())
		secs := int(left.Seconds())
		if secs > 60 {
			secs = 60
		}
		if secs < 2 {
			secs = 2
		}
		if endstate.TerminalState(g) == "working" {
			_, _ = hc.Wait(t, secs)
		} else {
			_, _ = hc.WaitQuiet(t, secs)
		}
		g, _ = hc.Get(t)
		now := time.Now()
		if !sys.IsNull() {
			r.noteForeign(st, name, turnsAt)
			r.noteGuards(st, guards)
		}
		for l, at := range w.Last() {
			p.mark(at, l)
		}
		if useEngine() {
			// fallback when the telemetry gives no values: engine counters through the relay's /metrics
			if c := serving.EngineCounters(10 * time.Second); c != nil {
				p.seeRunning(c["vllm:num_requests_running"])
				e := [2]float64{c["vllm:generation_tokens_total"], c["vllm:prompt_tokens_total"]}
				if (p.engineOK && e != p.engine) || c["vllm:num_requests_running"] > 0 {
					p.mark(now, "engine")
				}
				p.engine, p.engineOK = e, true
			}
		}
		if !g.Live() {
			observed = endstate.Exited
			if c, ok := g.Int("exit_code"); ok {
				exitCode = &c
			}
			finishedMS, _ = g.Int("finished_ms")
			break
		}
		status := endstate.TerminalState(g)
		turn, _ := g.Int("turn")
		if endstate.TurnEnded(status, turn, turn0) {
			_, _ = hc.WaitQuiet(t, 3) // settle: a tool may start work again at once
			g2, _ := hc.Get(t)
			t2, _ := g2.Int("turn")
			if g2.Live() && endstate.TerminalState(g2) == status && t2 == turn {
				if status == endstate.Blocked || status == endstate.Error {
					observed = status
					break
				}
				jobs := BackgroundJobs(st)
				if jobs > 0 {
					if pending != jobs {
						r.Log.Printf("turn ended with %d background job(s) running: the run goes on", jobs)
					}
					pending = jobs
					continue
				}
				st.BackgroundJobs = &jobs
				observed = endstate.Done
				break
			}
			g = g2
		}
		if time.Since(p.lastAt()) >= window {
			firedAt = time.Now()
			observed = endstate.Stalled
			r.Log.Printf("watchdog: no progress since %s (%s) for the %.0f s window", ISO(p.last), p.source,
				window.Seconds())
			break
		}
	}
	tEndSeen := time.Now()
	var endClock record.Clock
	if shadows != nil {
		tEndSeen, endClock = record.SampleClock()
	}
	close(stopSampler)
	<-samplerDone
	st.EngineMaxRunning = p.maxRunning
	select {
	case act := <-dropped:
		st.TestActions = append(st.TestActions, act)
	default:
		if o.TestRelayDrop {
			st.TestActions = append(st.TestActions, "test-relay-drop: the relay was not stopped before the end")
		}
	}
	if err := tr.Stop(); err != nil {
		st.Errors = append(st.Errors, "telemetry stop: "+err.Error())
	}
	if !sys.IsNull() {
		r.noteForeign(st, name, turnsAt)
		r.noteGuards(st, guards)
		if len(st.GuardBusy) > 0 {
			st.Labels["guard_busy"] = strings.Join(st.GuardBusy, ",")
		}
		st.ForeignEnd, _, _ = ForeignTerminals(name)
		if st.EngineMaxRunning > 1 {
			st.ForeignLoad = append(st.ForeignLoad, fmt.Sprintf("engine had %.0f requests running at once (the agent sends one at a time unless it runs subagents)", st.EngineMaxRunning))
		}
		if len(st.ForeignLoad) == 0 {
			st.Labels["foreign_load"] = "none seen"
		} else {
			st.Labels["foreign_load"] = "seen"
		}
	}
	screen := hc.Read(t)
	_ = os.MkdirAll(filepath.Join(dir, "artifacts/logs"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "artifacts/logs/agent.screen.txt"), []byte(screen), 0o644)
	latest, err := hc.Get(t)
	if err == nil {
		g = latest
	}
	exit := agentExitEvidence{Before: terminalSummary(g)}
	final := g
	if g.Live() {
		exit.ChildLive = childRunning(sandboxStatus)
		exit.StopRequested = TS{time.Now()}
		final = hc.KillAndWait(t)
		if final.Live() {
			exit.Forced = true
			n := killJail(st.JailRoot)
			st.TestActions = append(st.TestActions, fmt.Sprintf("SIGKILL %d jail process(es) after hc kill", n))
			final, _ = hc.Get(t)
		}
	}
	_ = writeJSON(filepath.Join(dir, "artifacts/runner/terminal.json"), terminalSummary(final))
	exit.After = terminalSummary(final)
	exitWriteErr := writeJSON(filepath.Join(dir, agentExitPath), exit)
	_, _ = hc.Rm(t)
	if finishAudit != nil {
		if err := finishAudit(); err != nil {
			st.Errors = append(st.Errors, "integrity audit: "+err.Error())
		}
	}

	files := session.Find(sessHost)
	summ := session.Summarize(files, time.Time{}, time.Time{})
	if observed == endstate.Done && summ.StopReason == "error" {
		// herdr shows the turn as ended, but omp ended it on a failed model request (RFC-0003 section 7 "error")
		observed = endstate.Error
		r.Log.Printf("the turn ended on an error: the last assistant message has stopReason error")
	}
	var tEnd time.Time
	switch observed {
	case endstate.Done, endstate.Blocked, endstate.Error:
		tEnd = summ.LastAssistant
		if tEnd.IsZero() {
			tEnd = summ.LastEvent
		}
	case endstate.Exited:
		if finishedMS > 0 {
			tEnd = time.UnixMilli(finishedMS)
		}
	case endstate.Stalled:
		tEnd = p.last // lead decision 8: the last progress event
	}
	if tEnd.IsZero() || (!t0.IsZero() && tEnd.Before(t0)) {
		if runnerInfra == "" && observed != endstate.Stalled {
			tEnd = tEndSeen
		}
	}
	if runnerInfra != "" {
		tEnd = tEndSeen
		observed = endstate.InfraFail
	}

	if shadows != nil {
		status, statusErr := readSandboxStatus(sandboxStatus)
		// For session- and watchdog-derived end times, an executor can still
		// write after t_end. The later state cannot certify that boundary.
		stoppedAtEnd := observed == endstate.Exited && finishedMS > 0 && tEnd.Equal(time.UnixMilli(finishedMS)) &&
			statusErr == nil && status.PID > 0 && status.Code != nil && !final.Live() &&
			!childRunning(sandboxStatus) && len(jailProcesses(st.JailRoot)) == 0
		bounds, err := shadows.Finish(tEnd, endClock, stoppedAtEnd)
		bounds.RelayRestarted = st.CaptureRelayRestarted
		st.CaptureBounds = &bounds
		if err != nil {
			st.Errors = append(st.Errors, "record snapshot producer close could not be persisted")
		}
	}

	var evidence []string
	if !sys.IsNull() && runnerInfra == "" {
		ev, err := r.tel(dir, st).InfraEvidence(dir, tEnd, InfraWindow)
		if err != nil {
			st.Errors = append(st.Errors, "telemetry infra evidence: "+err.Error())
		}
		evidence = append(evidence, ev...)
		for _, line := range ev {
			if strings.HasPrefix(line, "engine health check failed:") {
				exitWriteErr = errors.Join(exitWriteErr, writeJSON(filepath.Join(dir, engineHealthPath), true))
				break
			}
		}
	}
	if !sys.IsNull() {
		st.EngineAtEnd = engineSnapshot()
		if m, err := serving.Models(30 * time.Second); err == nil {
			_ = writeJSON(filepath.Join(dir, "artifacts/serving/models.json"), m)
		} else {
			st.Errors = append(st.Errors, "GET /v1/models through the run relay at the end: "+err.Error())
			if runnerInfra == "" {
				evidence = append(evidence, "GET /v1/models through the run relay failed at the end: "+err.Error())
			}
		}
	}
	st.Relay.Stop()
	r.Log.Printf("run relay stopped (%s)", st.Relay.StopHow)
	end, err := saveEngineBoundary(dir, "end", sys.IsNull())
	if err != nil {
		return err
	}
	if exitWriteErr != nil {
		return exitWriteErr
	}
	if err := writeJSON(filepath.Join(dir, relayExitPath), st.Relay); err != nil {
		return err
	}
	if !sys.IsNull() && runnerInfra == "" {
		evidence = append(evidence, boundaryInfraEvidence(dir, end)...)
	}
	out := endstate.Classify(observed, evidence, runnerInfra, exitCode, 0)
	if observed == endstate.Done && pending > 0 {
		out.Reason = "background jobs were seen during the run and ended before it"
	}
	st.Observed, st.EndState, st.EndReason, st.ChargedTo = observed, out.State, out.Reason, out.ChargedTo
	st.TEnd, st.TEndSeen, st.ExitCode = TS{tEnd}, TS{tEndSeen}, exitCode
	srcs := []string{}
	for s := range p.sources {
		srcs = append(srcs, s)
	}
	sort.Strings(srcs)
	if observed == endstate.Stalled && firedAt.Sub(p.last).Seconds() > p.longest {
		p.longest = firedAt.Sub(p.last).Seconds()
	}
	st.Watchdog = &Watchdog{StallWindowS: st.StallWindowS, Fired: !firedAt.IsZero(), FiredAt: TS{firedAt},
		LastProgressAt: TS{p.last}, LastProgressSource: p.source, LongestGapS: round3(p.longest),
		ProgressSources: srcs}
	if o.AppGate {
		lock, err := validate.LockDir(dir, true)
		if err != nil {
			return err
		}
		defer lock.Close()
		st.AppGate = true
	}
	st.Phase = "ran"
	if err := st.Save(dir); err != nil {
		return err
	}
	r.Log.Printf("end %s (observed %s) charged to %s; t_end %s; reason: %s", out.State, observed, out.ChargedTo,
		ISO(tEnd), out.Reason)
	if o.AppGate {
		gateCtx, stopGate := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stopGate()
		verdict, err := r.gateBeforeSeal(gateCtx, dir, st, o.HiddenFixtures)
		if err != nil {
			return fmt.Errorf("app gate evidence for %s: %w", runID, err)
		}
		r.Log.Printf("app gate %s: passed=%v", runID, verdict.Passed)
	}
	return nil
}

func round3(f float64) float64 { return float64(int64(f*1000+0.5)) / 1000 }

func boundaryInfraEvidence(dir string, end telemetry.Boundary) []string {
	var ev []string
	var start telemetry.Boundary
	if readJSON(filepath.Join(dir, telemetry.ArtifactPrepareBoundary), &start) == nil {
		if restarts := start.Restarts(end); restarts != nil && *restarts > 0 {
			ev = append(ev, fmt.Sprintf("engine restarted during the run (systemd observed %d)", *restarts))
		}
	}
	if active := end.UnitAfter["ActiveState"]; active != "" && active != "active" {
		ev = append(ev, "engine unit is "+active+" at the end")
	}
	return ev
}

// noteForeign records foreign omp work during the run: a foreign terminal working, or its turn counter advanced
// since delivery.
func (r *Runner) noteForeign(st *State, own string, turnsAt map[string]int64) {
	fs, _, err := ForeignTerminals(own)
	if err != nil {
		return
	}
	for _, f := range fs {
		t0, known := turnsAt[f.Address]
		var why string
		switch {
		case f.State == "working":
			why = "working"
		case known && f.Turn > t0:
			why = fmt.Sprintf("turn %d -> %d", t0, f.Turn)
		case !known:
			why = "appeared during the run (" + f.State + ")"
		}
		turnsAt[f.Address] = f.Turn
		if why != "" {
			line := fmt.Sprintf("%s %s: %s", f.At, f.Address, why)
			st.ForeignLoad = append(st.ForeignLoad, line)
			r.Log.Printf("foreign load: %s", line)
		}
	}
}

// relayDrop SIGTERMs the run's own relay as soon as the run's first request shows: relay bytes rise (the request is being
// sent) or the engine runs a request. It reports what it did on out.
func relayDrop(tr TelemetryRun, pid int, out chan<- string) {
	deadline := time.Now().Add(3 * time.Minute)
	var base int64
	haveBase := false
	if v := tr.Progress()["relay_bytes"]; v != nil {
		base, haveBase = *v, true
	}
	tk := time.NewTicker(100 * time.Millisecond)
	defer tk.Stop()
	for now := range tk.C {
		if now.After(deadline) {
			out <- "test-relay-drop: no request seen within 3 minutes; relay not stopped"
			return
		}
		snap := tr.Progress()
		why := ""
		if v := snap["relay_bytes"]; v != nil {
			if !haveBase {
				base, haveBase = *v, true
			} else if *v > base {
				why = fmt.Sprintf("relay_bytes %d -> %d", base, *v)
			}
		}
		if v := snap[ProgressRunning]; why == "" && v != nil && *v >= 1 {
			why = fmt.Sprintf("engine_requests_running %d", *v)
		}
		if why == "" {
			continue
		}
		err := syscall.Kill(pid, syscall.SIGTERM)
		out <- fmt.Sprintf("test-relay-drop: SIGTERM relay pid %d at %s (%s): %v", pid, ISO(now), why, err)
		return
	}
}
