package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// ------------------------------------------------------------------------------------------------ baseline

type baselineCard struct {
	Index      int      `json:"index"`
	MeanW      *float64 `json:"mean_w"`
	MinW       *float64 `json:"min_w"`
	MaxW       *float64 `json:"max_w"`
	Samples    int      `json:"samples"`
	MaxUtilPct *float64 `json:"max_util_pct"`
}

type baselineFile struct {
	Version   int              `json:"version"`
	TStart    string           `json:"t_start"`
	TEnd      string           `json:"t_end"`
	DurationS float64          `json:"duration_s"`
	Command   string           `json:"command"`
	Cards     []baselineCard   `json:"cards"`
	GPUs      []map[string]any `json:"gpus"`
	Engine    map[string]any   `json:"engine"`
	Idle      bool             `json:"idle"`
	IdleRule  string           `json:"idle_rule"`
	Note      string           `json:"note"`
	Clock     *clockInfo       `json:"clock"`
	Stderr    string           `json:"stderr,omitempty"`
	Errors    []string         `json:"probe_errors,omitempty"`
}

func runRemote(cfg Config, timeout time.Duration, argv ...string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	full := cfg.remote(argv...)
	cmd := exec.CommandContext(ctx, full[0], full[1:]...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &limitedWriter{w: &errb, n: 2000}
	err := cmd.Run()
	return out.Bytes(), errb.String(), err
}

func probeSum(sc *probeScrape, name string) float64 {
	tot := 0.0
	if sc == nil {
		return 0
	}
	for k, v := range sc.V {
		if v != nil && (k == name || strings.HasPrefix(k, name+"{")) {
			tot += *v
		}
	}
	return tot
}

// Baseline samples idle card power for cfg.BaselineDuration (60 s) at the start of Prepare and writes
// artifacts/telemetry/baseline.json. It blocks for about a minute. It returns an error only when it cannot write
// the run directory; a failed sample is recorded in baseline.json and makes energy.idle_w null later.
func (c *Collector) Baseline(runDir string) error {
	cfg := c.cfg
	if err := ensureDirs(runDir); err != nil {
		return err
	}
	before := takeSnapshot(cfg, true)
	var gpus []map[string]any
	if out, _, err := runRemote(cfg, 30*time.Second, cfg.NvidiaSMI,
		"--query-gpu=index,name,driver_version,power.limit,memory.total", "--format=csv,noheader"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			f := strings.Split(line, ",")
			if len(f) < 5 {
				continue
			}
			for i := range f {
				f[i] = strings.TrimSpace(f[i])
			}
			idx, err := strconv.Atoi(f[0])
			if err != nil {
				continue
			}
			gpus = append(gpus, map[string]any{"index": idx, "name": f[1], "driver": f[2], "power_limit": f[3],
				"memory_total": f[4]})
		}
	}
	secs := cfg.BaselineDuration.Seconds()
	ta := epoch(time.Now())
	out, stderr, err := runRemote(cfg, cfg.BaselineDuration+60*time.Second, "timeout", sprintf("%.1f", secs+0.5),
		cfg.NvidiaSMI, "--query-gpu="+GPUQuery, "--format=csv", "-lms", strconv.Itoa(cfg.GPUEveryMS))
	tb := epoch(time.Now())
	if err != nil {
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 124 { // 124: timeout ended the loop, as planned
			stderr = strings.TrimSpace(stderr + " " + errText(err))
		}
	}
	csvPath := filepath.Join(runDir, ArtifactBaselineCSV)
	if werr := os.WriteFile(csvPath, out, 0o644); werr != nil {
		return werr
	}
	after := takeSnapshot(cfg, true)
	off, utc := 0.0, 0.0
	if before.Clock != nil {
		off = before.Clock.OffsetS
	}
	if before.Info != nil {
		utc = before.Info.UTCOffsetS
	}
	cards := readNvidia(csvPath, utc, off)
	var per []baselineCard
	idle := len(cards) > 0
	for _, idx := range sortedCards(cards) {
		bc := baselineCard{Index: idx}
		sum := 0.0
		for _, s := range cards[idx] {
			if s.powerW != nil {
				w := *s.powerW
				sum += w
				bc.Samples++
				if bc.MinW == nil || w < *bc.MinW {
					bc.MinW = ptr(w)
				}
				if bc.MaxW == nil || w > *bc.MaxW {
					bc.MaxW = ptr(w)
				}
			}
			if s.utilPct != nil && (bc.MaxUtilPct == nil || *s.utilPct > *bc.MaxUtilPct) {
				bc.MaxUtilPct = ptr(*s.utilPct)
			}
		}
		if bc.Samples > 0 {
			bc.MeanW = ptr(round(sum/float64(bc.Samples), 3))
		}
		if bc.MaxUtilPct != nil && *bc.MaxUtilPct > 10 {
			idle = false
		}
		per = append(per, bc)
	}
	eng := map[string]any{}
	if before.Scrape != nil && after.Scrape != nil && before.Scrape.Err == "" && after.Scrape.Err == "" {
		g := probeSum(after.Scrape, kGen) - probeSum(before.Scrape, kGen)
		p := probeSum(after.Scrape, kPrompt) - probeSum(before.Scrape, kPrompt)
		run := []float64{probeSum(before.Scrape, kRunning), probeSum(after.Scrape, kRunning)}
		eng = map[string]any{"generation_tokens_delta": g, "prompt_tokens_delta": p, "requests_running": run}
		if g != 0 || p != 0 || run[0] != 0 || run[1] != 0 {
			idle = false
		}
	}
	var errs []string
	for _, s := range []snapshot{before, after} {
		if s.Error != "" {
			errs = append(errs, s.Error)
		}
	}
	return writeJSON(filepath.Join(runDir, ArtifactBaseline), baselineFile{
		Version: 1, TStart: isoS(ta), TEnd: isoS(tb), DurationS: r3(tb - ta),
		Command: sprintf("nvidia-smi --query-gpu=%s --format=csv -lms %d", GPUQuery, cfg.GPUEveryMS),
		Cards:   per, GPUs: gpus, Engine: eng, Idle: idle,
		IdleRule: "every card <= 10% utilisation and no engine tokens or running requests during the window",
		Note:     "engine loaded and idle (weights and KV cache in card memory); card power only",
		Clock:    before.Clock, Stderr: trunc(stderr, 500), Errors: errs})
}

// ------------------------------------------------------------------------------------------------ start / stop

type relayState struct {
	Log         string      `json:"log"`
	Stats       string      `json:"stats"`
	Size        *int64      `json:"size"`
	Inode       *uint64     `json:"inode"`
	StatsValues *RelayStats `json:"stats_values"`
}

func readRelayState(cfg Config) relayState {
	st := relayState{Log: cfg.RelayLog, Stats: cfg.RelayStats}
	if fi, err := os.Stat(cfg.RelayLog); err == nil {
		st.Size = ptr(fi.Size())
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			st.Inode = ptr(sys.Ino)
		}
	}
	if s, err := ReadRelayStats(cfg.RelayStats); err == nil {
		st.StatsValues = &s
	}
	return st
}

type procMeta struct {
	PID    int      `json:"pid,omitempty"`
	Argv0  []string `json:"argv0,omitempty"`
	TStart string   `json:"t_start,omitempty"`
	Output string   `json:"output,omitempty"`
	Error  string   `json:"error,omitempty"`
}

type relayCopy struct {
	State      relayState `json:"state"`
	Copied     bool       `json:"copied"`
	FromOffset int64      `json:"from_offset"`
	Bytes      int64      `json:"bytes"`
	Note       string     `json:"note,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

type startedMeta struct {
	T        string     `json:"t"`
	Snapshot snapshot   `json:"snapshot"`
	Relay    relayState `json:"relay"`
}

type stoppedMeta struct {
	T         string           `json:"t"`
	TDone     string           `json:"t_done"`
	ExitCodes map[string]*int  `json:"exit_codes"`
	Killed    []string         `json:"killed,omitempty"`
	Snapshot  snapshot         `json:"snapshot"`
	Relay     relayCopy        `json:"relay"`
	Lines     map[string]int64 `json:"lines"`
}

// collectorsMeta is artifacts/telemetry/collectors.json.
type collectorsMeta struct {
	Version int                 `json:"version"`
	RunID   string              `json:"run_id"`
	Config  map[string]any      `json:"config"`
	Started *startedMeta        `json:"started"`
	Procs   map[string]procMeta `json:"procs"`
	Stopped *stoppedMeta        `json:"stopped"`
}

// liveState applies the scraper's full/delta/gone lines to a current-value map (Progress needs no history).
type liveState map[string]float64

func (s liveState) apply(rec *scrapeLine) {
	if rec.Full {
		for k := range s {
			if _, ok := rec.V[k]; !ok {
				delete(s, k)
			}
		}
	}
	for _, k := range rec.Gone {
		delete(s, k)
	}
	for k, v := range rec.V {
		if v == nil {
			delete(s, k)
		} else {
			s[k] = *v
		}
	}
}

func (s liveState) sum(name string) *float64 {
	tot, seen := 0.0, false
	for k, v := range s {
		if k == name || strings.HasPrefix(k, name+"{") {
			tot += v
			seen = true
		}
	}
	if !seen {
		return nil
	}
	return &tot
}

type engineProgress struct {
	prompt, gen, running, waiting, kvPPM, kvRisePPM *int64
}

type collectorProc struct {
	name  string
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{} // closed when the process has exited and its output is flushed
	code  *int
}

// Run is the handle of one run's collectors; it implements TelemetryRun.
type Run struct {
	cfg    Config
	runDir string
	meta   collectorsMeta
	procs  []*collectorProc
	files  []*os.File
	logw   *lockedWriter

	eng   atomic.Pointer[engineProgress]
	lines map[string]*atomic.Int64

	mu       sync.Mutex
	relayPID uint64
	relayB   monotonic
	relayR   monotonic
	stopped  bool
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

func appendProbeSample(path string, s snapshot, src string) {
	if s.Scrape == nil || s.Scrape.V == nil {
		return
	}
	b, err := json.Marshal(map[string]any{"t": round(s.Scrape.T, 3), "full": true, "src": src, "v": s.Scrape.V})
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

// Start runs right before prompt delivery: it takes a probe snapshot (clock offset, engine unit state, one
// scrape) and starts the engine scraper, the GPU sampler and the engine log watcher as child processes owned by
// the returned Run. It returns an error only when it cannot write the run directory; a collector that fails to
// start is recorded in collectors.json and its fields come out null with a reason.
func (c *Collector) Start(runDir, runID string) (TelemetryRun, error) {
	r, err := c.start(runDir, runID)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (c *Collector) start(runDir, runID string) (*Run, error) {
	cfg := c.cfg
	if err := ensureDirs(runDir); err != nil {
		return nil, err
	}
	r := &Run{cfg: cfg, runDir: runDir, lines: map[string]*atomic.Int64{}}
	t := epoch(time.Now())
	snap := takeSnapshot(cfg, true)
	metricsPath := filepath.Join(runDir, ArtifactMetrics)
	appendProbeSample(metricsPath, snap, "start-probe")
	r.meta = collectorsMeta{Version: 1, RunID: runID, Config: cfg.describe(), Procs: map[string]procMeta{},
		Started: &startedMeta{T: isoS(t), Snapshot: snap, Relay: readRelayState(cfg)}}
	logf, err := os.OpenFile(filepath.Join(runDir, ArtifactCollectorsLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	r.files = append(r.files, logf)
	r.logw = &lockedWriter{w: logf}

	// Seed progress from the start probe's scrape, so Progress has values before the scraper's first line.
	state := liveState{}
	if snap.Scrape != nil {
		state.apply(&scrapeLine{Full: true, V: snap.Scrape.V})
	}
	monoP, monoG := &monotonic{}, &monotonic{}
	// kvRise accumulates every rise of the KV gauge: during a chunked prefill this build moves no token counter,
	// but each chunk allocates KV blocks, so this is the one monotonic engine signal that moves then.
	var kvLast, kvRise *int64
	publish := func() {
		ep := &engineProgress{prompt: iptr(monoP.next(state.sum(kPrompt))), gen: iptr(monoG.next(state.sum(kGen))),
			running: iptr(state.sum(kRunning)), waiting: iptr(state.sum(kWaiting))}
		if kv := state.sum(kKV); kv != nil {
			ppm := int64(math.Round(*kv * 1e6))
			ep.kvPPM = &ppm
			if kvRise == nil {
				kvRise = i64(0)
			} else if kvLast != nil && ppm > *kvLast {
				kvRise = i64(*kvRise + ppm - *kvLast)
			}
			kvLast = &ppm
		}
		ep.kvRisePPM = kvRise
		r.eng.Store(ep)
	}
	if snap.Scrape != nil && snap.Scrape.V != nil {
		publish()
	}

	metricsFile, err := os.OpenFile(metricsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	r.files = append(r.files, metricsFile)
	r.spawn("engine_scraper", cfg.scraperArgv(), ArtifactMetrics, func(line []byte) {
		_, _ = metricsFile.Write(line)
		var rec scrapeLine
		if json.Unmarshal(line, &rec) == nil && rec.Kind != "header" && rec.Err == nil && rec.V != nil {
			state.apply(&rec)
			publish()
		}
	}, nil)

	gpuFile, err := os.OpenFile(filepath.Join(runDir, ArtifactNvidia), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	r.files = append(r.files, gpuFile)
	r.spawn("gpu_sampler", cfg.gpuArgv(), ArtifactNvidia, func(line []byte) { _, _ = gpuFile.Write(line) }, nil)

	streamFile, err := os.OpenFile(filepath.Join(runDir, ArtifactEngineStream), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	r.files = append(r.files, streamFile)
	stamp := func(line []byte) {
		buf := make([]byte, 0, len(line)+20)
		buf = strconv.AppendFloat(buf, epoch(time.Now()), 'f', 3, 64)
		buf = append(buf, ' ')
		buf = append(buf, bytes.TrimRight(line, "\r\n")...)
		_, _ = streamFile.Write(append(buf, '\n'))
	}
	r.spawn("engine_log", cfg.engineLogArgv(), ArtifactEngineStream, stamp, func(code *int) {
		rc := -1
		if code != nil {
			rc = *code
		}
		stamp([]byte(sprintf("##lmark stream-end rc=%d", rc)))
	})
	if err := r.save(); err != nil {
		return nil, err
	}
	return r, nil
}

// spawn starts one collector. Its stdout is read line by line into onLine (from one goroutine, in order); onEnd
// runs after the process exited and its output was read.
func (r *Run) spawn(name string, argv []string, output string, onLine func([]byte), onEnd func(*int)) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stderr = r.logw
	stdin, err := cmd.StdinPipe()
	var stdout io.ReadCloser
	if err == nil {
		stdout, err = cmd.StdoutPipe()
	}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		r.meta.Procs[name] = procMeta{Argv0: argv[:min(len(argv), 8)], Error: errText(err), Output: output}
		return
	}
	cnt := &atomic.Int64{}
	r.lines[name] = cnt
	p := &collectorProc{name: name, cmd: cmd, stdin: stdin, done: make(chan struct{})}
	r.procs = append(r.procs, p)
	short := make([]string, 0, 8)
	for _, a := range argv[:min(len(argv), 8)] {
		if len(a) > 120 {
			a = a[:40] + "…(" + strconv.Itoa(len(a)) + " bytes)"
		}
		short = append(short, a)
	}
	r.meta.Procs[name] = procMeta{PID: cmd.Process.Pid, Argv0: short, TStart: isoS(epoch(time.Now())), Output: output}
	go func() {
		br := bufio.NewReaderSize(stdout, 1<<16)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				if line[len(line)-1] != '\n' {
					line = append(line, '\n')
				}
				onLine(line)
				cnt.Add(1)
			}
			if err != nil {
				break
			}
		}
		werr := cmd.Wait()
		code := 0
		if werr != nil {
			code = -1
			var ee *exec.ExitError
			if errors.As(werr, &ee) {
				code = ee.ExitCode()
			}
		}
		p.code = &code
		if onEnd != nil {
			onEnd(&code)
		}
		close(p.done)
	}()
}

func (r *Run) save() error {
	return writeJSON(filepath.Join(r.runDir, ArtifactCollectors), r.meta)
}

// Progress returns cheap, non-blocking counters for the stall watchdog (RFC-0003 section 8); nil when unknown.
// Counters only go up (engine and relay restarts are folded in). See README.md for the keys and the caveat that
// this engine build moves no token counter during prefill.
func (r *Run) Progress() map[string]*int64 {
	out := map[string]*int64{"engine_prompt_tokens": nil, "engine_generation_tokens": nil,
		"engine_requests_running": nil, "engine_requests_waiting": nil, "engine_kv_usage_ppm": nil,
		"engine_kv_rise_ppm": nil, "relay_bytes": nil, "relay_requests": nil}
	if ep := r.eng.Load(); ep != nil {
		out["engine_prompt_tokens"], out["engine_generation_tokens"] = ep.prompt, ep.gen
		out["engine_requests_running"], out["engine_requests_waiting"] = ep.running, ep.waiting
		out["engine_kv_usage_ppm"], out["engine_kv_rise_ppm"] = ep.kvPPM, ep.kvRisePPM
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, err := ReadRelayStats(r.cfg.RelayStats); err == nil {
		if r.relayPID != 0 && s.PID != r.relayPID { // a new relay instance: its counters start again from 0
			r.relayB.next(ptr(0.0))
			r.relayR.next(ptr(0.0))
		}
		r.relayPID = s.PID
		out["relay_bytes"] = iptr(r.relayB.next(ptr(float64(s.BytesUp + s.BytesDown))))
		out["relay_requests"] = iptr(r.relayR.next(ptr(float64(s.ReqsTotal))))
	}
	return out
}

// Stop runs right after t_end: it closes the collectors' stdin (their remote side exits), waits up to
// cfg.StopTimeout in total, kills what is left, takes the closing probe snapshot, copies the relay log written
// during the run and saves collectors.json. Calling it again does nothing.
func (r *Run) Stop() error {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	r.stopped = true
	r.mu.Unlock()
	t := epoch(time.Now())
	for _, p := range r.procs {
		_ = p.stdin.Close()
	}
	deadline := time.Now().Add(r.cfg.StopTimeout)
	var killed []string
	for _, p := range r.procs {
		select {
		case <-p.done:
			continue
		case <-time.After(time.Until(deadline)):
		}
		killed = append(killed, p.name)
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
			<-p.done
		}
	}
	codes := map[string]*int{}
	for _, p := range r.procs {
		codes[p.name] = p.code
	}
	snap := takeSnapshot(r.cfg, true)
	appendProbeSample(filepath.Join(r.runDir, ArtifactMetrics), snap, "stop-probe")
	var firstErr error
	for _, f := range r.files {
		if err := f.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	lines := map[string]int64{}
	for k, v := range r.lines {
		lines[k] = v.Load()
	}
	rc := copyRelayLog(r.cfg, r.meta.Started.Relay, filepath.Join(r.runDir, ArtifactRelayLog))
	r.meta.Stopped = &stoppedMeta{T: isoS(t), TDone: isoS(epoch(time.Now())), ExitCodes: codes, Killed: killed,
		Snapshot: snap, Relay: rc, Lines: lines}
	if err := r.save(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// copyRelayLog copies the part of the relay log written since Start into dst.
func copyRelayLog(cfg Config, start relayState, dst string) relayCopy {
	st := readRelayState(cfg)
	out := relayCopy{State: st}
	if st.Size == nil {
		out.Reason = sprintf("no relay log at %s (the running relay does not log; see README.md, The relay)", cfg.RelayLog)
		return out
	}
	off := int64(0)
	if start.Size != nil {
		off = *start.Size
	} else {
		out.Note = "relay log appeared during the run; copied from its start"
	}
	if (start.Inode != nil && st.Inode != nil && *start.Inode != *st.Inode) || *st.Size < off {
		off = 0
		out.Note = "relay log replaced or truncated during the run; copied from its start"
	}
	src, err := os.Open(cfg.RelayLog)
	if err != nil {
		out.Reason = "relay log not readable: " + errText(err)
		return out
	}
	defer src.Close()
	if _, err := src.Seek(off, io.SeekStart); err != nil {
		out.Reason = errText(err)
		return out
	}
	d, err := os.Create(dst)
	if err != nil {
		out.Reason = errText(err)
		return out
	}
	n, err := io.Copy(d, src)
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		out.Reason = errText(err)
		return out
	}
	out.Copied, out.FromOffset, out.Bytes = true, off, n
	return out
}
