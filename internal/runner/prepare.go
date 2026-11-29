package runner

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/endstate"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/hc"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/sandbox"
	"automagik.si/lmark/internal/schema"
	"automagik.si/lmark/internal/serving"
	"automagik.si/lmark/internal/taskmanifest"
)

// Spec is lmark's spec version for 0.1 records.
const Spec = "lmark/0.1"

// Session directories inside the jail.
const (
	SessionDirIn = jail.HomeIn + "/sessions"
	WarmupDirIn  = jail.HomeIn + "/warmup-sessions"
)

// Defaults of the protocol (RFC-0003).
const (
	DefaultStallWindowS = 1800.0
	InfraWindow         = 120 * time.Second
	DeliveryWait        = 180 * time.Second
	WarmupLimit         = 600 * time.Second
	PromptPlaceholder   = "<prompt: the task PROMPT.md bytes, see prompt.source_sha256>"
)

// Runner runs prepare, run and record.
type Runner struct {
	Repo string
	// NewTel builds the telemetry of one run from its relay log and stats paths.
	NewTel func(relayLog, relayStats string) Telemetry
	Log    *Logger
}

// New finds the repo and returns a runner using the given telemetry.
func New(newTel func(relayLog, relayStats string) Telemetry) (*Runner, error) {
	repo, err := RepoRoot()
	if err != nil {
		return nil, err
	}
	if newTel == nil {
		newTel = func(string, string) Telemetry { return NoopTelemetry{} }
	}
	return &Runner{Repo: repo, NewTel: newTel, Log: &Logger{}}, nil
}

// PrepareOptions are the options of `lmark prepare`.
type PrepareOptions struct {
	SupplyChain    bool
	RecordCapture  bool
	IntegrityAudit bool
	Task           string
	System         string
	StallWindowS   float64
	RerunOf        string
	NewSession     bool
	AllowEnvDrift  bool
	Labels         map[string]string
	Guards         []string
}

func allocate(task, system string) (int, string, error) {
	base := filepath.Join(Store(), task, system)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return 0, "", err
	}
	for {
		ents, err := os.ReadDir(base)
		if err != nil {
			return 0, "", err
		}
		n := 0
		for _, e := range ents {
			if i, err := strconv.Atoi(e.Name()); err == nil && i > n {
				n = i
			}
		}
		n++
		d := filepath.Join(base, strconv.Itoa(n))
		if err := os.Mkdir(d, 0o755); err == nil {
			return n, d, nil
		} else if !errors.Is(err, fs.ErrExist) {
			return 0, "", err
		}
	}
}

func shortUID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Foreign is a live omp terminal on this host that is not the run's own (for example the owner testing the model
// by hand on the same engine).
type Foreign struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Turn    int64  `json:"turn"`
	At      string `json:"at"`
}

// WatchTerminals are terminals to check by address besides the hc ls scan (LMARK_WATCH_TERMINALS, comma list).
func WatchTerminals() []string {
	var out []string
	for _, t := range strings.Split(os.Getenv("LMARK_WATCH_TERMINALS"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ForeignTerminals lists the live omp terminals on this host that are not the run's (own is the run's terminal
// name prefix), and the live lmark terminals of other runs.
func ForeignTerminals(own string) ([]Foreign, []string, error) {
	ts, err := hc.Ls()
	if err != nil {
		return nil, nil, fmt.Errorf("hc ls: %w", err)
	}
	now := ISO(time.Now())
	seen := map[string]bool{}
	var foreign []Foreign
	var lm []string
	for _, t := range ts {
		addr, name := t.Str("address"), t.Str("name")
		if !t.Live() || strings.Contains(addr, "/") || (own != "" && (name == own || strings.HasPrefix(name, own+"-"))) {
			continue // other hosts' terminals do not reach this engine's relay
		}
		labels, _ := t["labels"].(map[string]any)
		_, lmLabel := labels["lmark"]
		if strings.HasPrefix(name, "lm-") || lmLabel {
			lm = append(lm, addr+" "+name)
			continue
		}
		if t.Str("agent") == "omp" {
			turn, _ := t.Int("turn")
			foreign = append(foreign, Foreign{addr, name, statusOf(t), turn, now})
			seen[addr] = true
		}
	}
	for _, w := range WatchTerminals() {
		if seen[w] {
			continue
		}
		g, err := hc.Get(w)
		if err != nil || !g.Live() {
			continue
		}
		turn, _ := g.Int("turn")
		foreign = append(foreign, Foreign{w, g.Str("name"), endstate.TerminalState(g), turn, now})
	}
	return foreign, lm, nil
}

func statusOf(t hc.Answer) string { return endstate.TerminalState(t) }

// CheckExclusive refuses to start while another lmark terminal is live or the engine serves requests (one GPU
// workload at a time); the owner's terminals are guards (guard.go), waited for before it. It returns the foreign
// omp terminals seen, for the record.
func CheckExclusive(own string) ([]Foreign, error) {
	foreign, lm, err := ForeignTerminals(own)
	if err != nil {
		return nil, err
	}
	if len(lm) > 0 {
		return foreign, fmt.Errorf("another lmark terminal is live (one GPU workload at a time): %s", strings.Join(lm, ", "))
	}
	return foreign, engineIdle()
}

// Prepare creates the run directory, the jail, the workspace and a fresh profile, runs the sandbox check and the
// warm-up (RFC-0003 section 3), and returns the run id.
func (r *Runner) Prepare(o PrepareOptions) (string, error) {
	sys, err := LoadSystem(r.Repo, o.System)
	if err != nil {
		return "", err
	}
	manifest, _, err := taskmanifest.Load(r.Repo, o.Task)
	if err != nil {
		return "", err
	}
	if err := lmarkLive(""); err != nil {
		return "", err
	}
	n, dir, err := allocate(o.Task, o.System)
	if err != nil {
		return "", err
	}
	runID := fmt.Sprintf("%s/%s/%d", o.Task, o.System, n)
	r.Log = &Logger{path: filepath.Join(dir, "artifacts/logs/runner.log")}
	commit, dirty := RunnerCommit(r.Repo)
	tc := jail.DefaultToolchain()
	uid := shortUID()
	if o.StallWindowS <= 0 {
		o.StallWindowS = DefaultStallWindowS
	}
	labels := o.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	if _, reserved := labels["record_capture"]; reserved {
		return "", fmt.Errorf("record_capture is set by --record")
	}
	if _, reserved := labels["supply_chain"]; reserved {
		return "", fmt.Errorf("supply_chain is set by --supply-chain")
	}
	if o.SupplyChain {
		labels["supply_chain"] = sandbox.AgentNetworkPolicy
	}
	if o.RecordCapture {
		labels["record_capture"] = record.Policy
	}
	st := &State{SupplyChain: o.SupplyChain, RecordCapture: o.RecordCapture, RunID: runID, Task: o.Task, SystemID: o.System, N: n, UID: uid, RerunOf: o.RerunOf, Labels: labels,
		Phase: "preparing", Errors: []string{}, StallWindowS: o.StallWindowS, NewSession: o.NewSession,
		RunnerCommit: commit, RunnerDirty: dirty, RunnerBinarySHA256: sha256File(tc.Lmark),
		JailRoot: filepath.Join(JailRoot(), uid), Toolchain: tc, TPrepareStart: TS{time.Now()}}
	if o.RecordCapture {
		if err := r.prepareCapture(dir, st); err != nil {
			return runID, err
		}
	}
	if err := st.Save(dir); err != nil {
		return "", err
	}
	r.Log.Printf("prepare %s uid %s (runner %s%s)", runID, uid, short(commit), map[bool]string{true: "+dirty"}[dirty])
	fail := func(err error) (string, error) {
		st.Phase = "prepare-failed"
		st.Errors = append(st.Errors, "prepare: "+err.Error())
		if st.Relay != nil {
			st.Relay.Stop()
		}
		_ = st.Save(dir)
		if st.RecordCapture {
			if _, closeErr := record.Finalize(dir, runID, record.Boundaries{}, st.TPrepareStart.Time); closeErr != nil {
				r.Log.Printf("partial capture close: %v", closeErr)
			}
		}
		r.Log.Printf("prepare FAILED: %v", err)
		return runID, err
	}
	rr, err := startRelay(dir, 0, sys.IsNull(), o.IntegrityAudit, st.captureRun())
	if err != nil {
		return fail(fmt.Errorf("run relay: %w", err))
	}
	st.Relay = rr
	UseRelay(rr)
	_ = st.Save(dir)
	undo := abortOnSignal(dir, rr, "prepare-failed", "lmark prepare interrupted")
	defer undo()
	r.Log.Printf("run relay: lmark-relay pid %d on 127.0.0.1:%d, log %s", rr.PID, rr.Port, RelayLogPath)
	st.Guards = o.Guards
	waits, err := WaitGuards(o.Guards, r.Log)
	st.GuardWaits = append(st.GuardWaits, waits...)
	if err != nil {
		return fail(err)
	}
	if !sys.IsNull() {
		if _, err := CheckExclusive(""); err != nil {
			return fail(err)
		}
	}
	if _, err := saveEngineBoundary(dir, "prepare", sys.IsNull()); err != nil {
		return fail(err)
	}
	baseline := make(chan error, 1)
	if !sys.IsNull() {
		tel := r.tel(dir, st)
		go func() { baseline <- tel.Baseline(dir) }()
	} else {
		baseline <- nil
	}

	live := taskmanifest.EnvironmentLock(tc)
	st.EnvironmentLock = live
	want, _ := manifest["environment"].(map[string]any)
	if live["runtime_digest"] != want["runtime_digest"] && !o.AllowEnvDrift {
		return fail(fmt.Errorf("the live environment differs from tasks/%s/environment.lock.json (%v vs %v): rerun "+
			"lmark task-manifest", o.Task, live["runtime_digest"], want["runtime_digest"]))
	}
	j := st.Jail()
	if err := j.Create(); err != nil {
		return fail(err)
	}
	if err := copyTree(filepath.Join(r.Repo, "tasks", o.Task, "starter"), j.Work()); err != nil {
		return fail(fmt.Errorf("workspace: %w", err))
	}
	if !sys.IsNull() {
		if err := r.prepareProfile(st, sys); err != nil {
			return fail(err)
		}
		if v := ompVersion(tc.Omp); sys.HarnessVersion != "" && v != sys.HarnessVersion {
			return fail(fmt.Errorf("omp binary reports %q, system %s names %s", v, sys.ID, sys.HarnessVersion))
		}
	}
	if err := writeJSON(filepath.Join(dir, "artifacts/runner/jail.json"),
		map[string]any{"describe": j.Describe(), "argv_prefix": j.Argv(nil)}); err != nil {
		return fail(err)
	}
	r.Log.Printf("sandbox check (inside the jail, as a herdr terminal)")
	sc, err := r.sandboxCheck(dir, st, "chk")
	if err != nil {
		return fail(err)
	}
	st.SandboxCheck = sc
	_ = st.Save(dir)
	if !sc.Passed {
		var bad []string
		for _, c := range sc.Checks {
			if !c.OK {
				bad = append(bad, c.Name)
			}
		}
		return fail(fmt.Errorf("sandbox check failed: %s", strings.Join(bad, ", ")))
	}
	var names []string
	for _, c := range sc.Checks {
		names = append(names, c.Name)
	}
	r.Log.Printf("sandbox check passed: %s", strings.Join(names, ", "))
	if err := <-baseline; err != nil {
		st.Errors = append(st.Errors, "telemetry baseline: "+err.Error())
		r.Log.Printf("telemetry baseline failed: %v", err)
	}
	if !sys.IsNull() {
		f, _, err := serving.RemoteFacts(2 * time.Minute)
		if err != nil {
			return fail(fmt.Errorf("serving facts (read-only incus exec): %w", err))
		}
		_ = writeJSON(filepath.Join(dir, "artifacts/serving/facts-prepare.json"), f)
		r.Log.Printf("warm-up")
		if err := r.warmup(dir, st, sys); err != nil {
			return fail(err)
		}
		if err := captureModels(dir, modelsPreparePath); err != nil {
			return fail(fmt.Errorf("GET /v1/models through the run relay after warm-up: %w", err))
		}
		if _, err := readModelSnapshot(dir, modelsPreparePath); err != nil {
			return fail(fmt.Errorf("prepare model snapshot: %w", err))
		}
		cfg, err := r.effectiveConfig(st)
		if err != nil {
			return fail(fmt.Errorf("effective config: %w", err))
		}
		red := redactConfig(cfg)
		st.EffectiveConfig = red
		if err := writeJSON(filepath.Join(dir, "artifacts/harness/effective-config.json"), red); err != nil {
			return fail(err)
		}
		psha, files, roles := profileHash(j, cfg)
		psha2, _, _ := profileHash(j, cfg)
		st.ProfileSHA256, st.ProfileSHA256Again, st.ProfileFiles, st.Roles = psha, psha2, files, roles
		if err := os.MkdirAll(filepath.Join(dir, "artifacts/profile"), 0o755); err != nil {
			return fail(err)
		}
		for _, f := range []string{"models.yml", "config.yml"} {
			if err := copyTree(filepath.Join(j.ProfileDir(), f), filepath.Join(dir, "artifacts/profile", f)); err != nil {
				return fail(fmt.Errorf("profile artifact: %w", err))
			}
		}
		r.Log.Printf("warm-up %s in %.1f s; profile_sha256 %s (second computation %s)", st.WarmupOutcome,
			st.TWarmupEnd.Sub(st.TWarmupStart.Time).Seconds(), psha, psha2)
	}
	st.Phase = "prepared"
	st.TPrepareEnd = TS{time.Now()}
	r.Log.Printf("prepared; the run relay keeps running for lmark run")
	return runID, st.Save(dir)
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func ompVersion(bin string) string {
	out, err := execOut(time.Minute, bin, "--version")
	if err != nil {
		return ""
	}
	m := regexp.MustCompile(`(\d+\.\d+\.\d+)`).FindStringSubmatch(out)
	if m == nil {
		return ""
	}
	return m[1]
}

func hostFactsForCheck() (string, []string, []int) {
	home, _ := os.UserHomeDir()
	uid := os.Getuid()
	paths := []string{Store(), JailRoot(), taskmanifest.MainCheckout(), fmt.Sprintf("/run/user/%d", uid),
		fmt.Sprintf("/run/user/%d/bus", uid), "/var/lib/incus/unix.socket", "/var/snap/lxd/common/lxd/unix.socket",
		"/run/systemd/private", "/run/dbus/system_bus_socket"}
	if repo, err := RepoRoot(); err == nil {
		paths = append(paths, repo)
	}
	if s := os.Getenv("HC_TERMINAL_SOCKET"); s != "" {
		paths = append(paths, s)
	}
	var gids []int
	for _, g := range []string{"sudo", "incus-admin", "lxd", "incus", "docker", "adm"} {
		if gr, err := user.LookupGroup(g); err == nil {
			if id, err := strconv.Atoi(gr.Gid); err == nil {
				gids = append(gids, id)
			}
		}
	}
	return home, paths, gids
}

// sandboxCheck runs `lmark sandbox-check --inside` in the jail as a herdr terminal and returns its result.
func (r *Runner) sandboxCheck(dir string, st *State, suffix string) (*sandbox.Result, error) {
	j := st.Jail()
	home, paths, gids := hostFactsForCheck()
	outIn := jail.HomeIn + "/.lmark/sandbox-check.json"
	outHost := filepath.Join(j.Home(), ".lmark/sandbox-check.json")
	if _, err := os.Stat(outHost); err == nil {
		_ = os.Rename(outHost, outHost+".old")
	}
	prog := []string{jail.LmarkIn, "sandbox-check", "--inside", "--out", outIn, "--host-home", home,
		"--expect-env", strings.Join(j.EnvNames(), ","), "--relay", serving.Relay + "/v1/models",
		"--writable", jail.WorkIn, "--writable", jail.HomeIn, "--writable", "/tmp"}
	if st.SupplyChain {
		prog = append(prog, "--private-network", "--registry", app.LoopbackURL(j.RegistryPort)+gate.RegistryHealthPath)
	} else if fixture := os.Getenv("LMARK_SANDBOX_CHECK_REGISTRY"); fixture != "" {
		prog = append(prog, "--registry", fixture)
	}
	for _, p := range paths {
		prog = append(prog, "--host-path", p)
	}
	for _, g := range gids {
		prog = append(prog, "--deny-gid", strconv.Itoa(g))
	}
	if st, err := os.Stat(filepath.Join(j.Work(), "brand")); err == nil && st.IsDir() {
		prog = append(prog, "--readonly", jail.WorkIn+"/brand")
	}
	name := "lm-" + st.UID + "-" + suffix
	argv, finish, err := prepareNetwork(dir, st, j, suffix, prog)
	if err != nil {
		return nil, err
	}
	defer finish()
	a, err := hc.RunBG(name, "lmark="+st.RunID, j.Root, argv)
	if err != nil {
		return nil, err
	}
	t := a.Str("address")
	deadline := time.Now().Add(5 * time.Minute)
	var g hc.Answer
	for time.Now().Before(deadline) {
		_, _ = hc.WaitQuiet(t, 60)
		g, _ = hc.Get(t)
		if !g.Live() {
			break
		}
	}
	screen := hc.Read(t)
	if g.Live() {
		hc.KillAndWait(t)
	}
	_, _ = hc.Rm(t)
	_ = os.MkdirAll(filepath.Join(dir, "artifacts/logs"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "artifacts/logs/sandbox-check-"+suffix+".screen.txt"), []byte(screen), 0o644)
	var res sandbox.Result
	if err := readJSON(outHost, &res); err != nil {
		code, _ := g.Int("exit_code")
		return &sandbox.Result{Passed: false, RanAt: ISO(time.Now()), Checks: []sandbox.Check{{Name: "ran", OK: false,
			Detail: fmt.Sprintf("no result file; exit %d", code)}}, AbstractSockets: []string{}}, nil
	}
	dst := filepath.Join(dir, "artifacts/sandbox-check.json")
	if suffix != "chk" {
		dst = filepath.Join(dir, "sandbox-check-"+suffix+".json")
	}
	if err := os.Rename(outHost, dst); err != nil {
		return nil, err
	}
	if err := finish(); err != nil {
		return nil, err
	}
	return &res, nil
}

// SandboxRecheck reruns the in-jail check of a prepared run (`lmark sandbox-check <run-id>`).
func (r *Runner) SandboxRecheck(runID string) (*sandbox.Result, error) {
	dir := RunDir(runID)
	st, err := LoadState(dir)
	if err != nil {
		return nil, err
	}
	if st.Relay == nil {
		return nil, fmt.Errorf("%s has no run relay (prepared before runs had their own relay)", runID)
	}
	if !st.Relay.Alive() {
		// the jailed models.yml points at this port; the relay runs for the check only
		rr, err := StartRelay(dir, st.Relay.Port, st.SystemID == "null" || st.SystemID == canarySystem)
		if err != nil {
			return nil, fmt.Errorf("run relay for the check: %w", err)
		}
		defer rr.Stop()
		UseRelay(rr)
	} else {
		UseRelay(st.Relay)
	}
	return r.sandboxCheck(dir, st, fmt.Sprintf("re%d", time.Now().Unix()%100000))
}

func prepareNetwork(dir string, st *State, j jail.Jail, phase string, program []string) ([]string, func() error, error) {
	if !j.PrivateNetwork {
		return j.Argv(program), func() error { return nil }, nil
	}
	setup, wrap, finish, err := gate.StartAgentRoutes(dir, st.RunID, phase, j, st.Relay.Port)
	if err != nil {
		return nil, nil, err
	}
	return j.Argv(wrap(program), append(setup, "--unshare-user", "--disable-userns")...),
		sync.OnceValue(func() error { return finish(time.Time{}) }), nil
}

// OmpFlags is RFC-0003 section 4, in order. The model carries its provider prefix (models.yml provider gpu-host).
func OmpFlags(sys System, sessionDir string) []string {
	thinking := ""
	if sys.Thinking != nil {
		thinking = *sys.Thinking
	}
	return []string{"--profile", jail.ProfileArg, "--model", sys.ModelArg, "--thinking", thinking,
		"--offline", "--no-spotlight", "--no-judge",
		"--auto-approve", "--approval-mode", "yolo",
		"--no-skills", "--no-context-files", "--no-extensions", "--no-rules",
		"--no-title", "--no-prewalk",
		"--session-dir", sessionDir}
}

const canarySystem = "integrity-canary"

// AgentArgv is the program run inside the jail: omp, or the null agent with omp's argv shape.
func AgentArgv(sys System, sessionDir string, message *string) []string {
	var a []string
	if sys.IsNull() {
		if sys.ID == canarySystem {
			a = []string{jail.LmarkIn, "integrity", "canary-agent", "--profile", jail.ProfileArg, "--session-dir", sessionDir}
		} else {
			a = []string{jail.LmarkIn, "null-agent", "--profile", jail.ProfileArg, "--session-dir", sessionDir}
		}
	} else {
		a = append([]string{jail.OmpIn}, OmpFlags(sys, sessionDir)...)
	}
	if message != nil {
		a = append(a, *message)
	}
	return a
}

func engineSnapshot() map[string]any {
	c := serving.EngineCounters(10 * time.Second)
	if c == nil {
		return nil
	}
	out := map[string]any{"t": ISO(time.Now())}
	for k, v := range c {
		out[k] = v
	}
	return out
}

// warmup starts omp with the run flags and no message, waits until it is idle, then ends it (RFC-0003 section 3).
func (r *Runner) warmup(dir string, st *State, sys System) error {
	j := st.Jail()
	argv, finish, err := prepareNetwork(dir, st, j, "warmup", AgentArgv(sys, WarmupDirIn, nil))
	if err != nil {
		return err
	}
	defer finish()
	st.TWarmupStart = TS{time.Now()}
	st.EngineAtWarmup = engineSnapshot()
	a, err := hc.RunBG("lm-"+st.UID+"-warm", "lmark="+st.RunID, j.Root, argv)
	if err != nil {
		return err
	}
	t := a.Str("address")
	deadline := time.Now().Add(WarmupLimit)
	outcome := "timeout"
	var g hc.Answer
	splash := 0
	for time.Now().Before(deadline) {
		g, _ = hc.Get(t)
		if endstate.TerminalState(g) == "working" {
			_, _ = hc.Wait(t, 30)
		} else {
			_, _ = hc.WaitQuiet(t, 3)
		}
		g, _ = hc.Get(t)
		screen := hc.Read(t)
		lines := strings.Split(screen, "\n")
		if len(lines) > 40 {
			lines = lines[len(lines)-40:]
		}
		tail := strings.Join(lines, "\n")
		if !g.Live() {
			code, _ := g.Int("exit_code")
			outcome = fmt.Sprintf("exited %d", code)
			break
		}
		if strings.Contains(tail, "Setup step") {
			outcome = "setup-question"
			break
		}
		state := endstate.TerminalState(g)
		if state == "blocked" {
			outcome = "blocked"
			break
		}
		if strings.Contains(tail, "press ⏎ to skip") {
			splash++
			if splash >= 3 {
				_, _, _ = runHC(time.Minute, "keys", t, "enter")
				splash = 0
			}
			continue
		}
		if (state == "idle" || state == "done") && !strings.Contains(tail, "Optimizing skills") {
			outcome = "idle"
			break
		}
	}
	screen := hc.Read(t)
	_ = os.MkdirAll(filepath.Join(dir, "artifacts/logs"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "artifacts/logs/warmup.screen.txt"), []byte(screen), 0o644)
	if g.Live() {
		g = hc.KillAndWait(t)
	}
	if g.Live() {
		killJail(st.JailRoot)
	}
	_ = writeJSON(filepath.Join(dir, "artifacts/runner/warmup-terminal.json"), terminalSummary(g))
	_, _ = hc.Rm(t)
	st.TWarmupEnd = TS{time.Now()}
	st.WarmupOutcome = outcome
	st.EngineAfterWarmup = engineSnapshot()
	if outcome != "idle" {
		return fmt.Errorf("warm-up did not reach idle: %s (fix the template so that no question appears)", outcome)
	}
	return finish()
}

// terminalSummary keeps the fields of `hc get` worth saving (not the 17 KB bwrap argv).
func terminalSummary(g hc.Answer) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"address", "name", "state", "status", "turn", "exit_code", "signal", "finished_ms",
		"created_ms", "labels"} {
		if v, ok := g[k]; ok {
			out[k] = v
		}
	}
	return out
}

func (r *Runner) prepareProfile(st *State, sys System) error {
	if sys.ProfileTemplate == nil {
		return fmt.Errorf("system %s names no profile template", sys.ID)
	}
	profileDir := st.Jail().ProfileDir()
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"models.yml", "config.yml"} {
		if err := copyTree(filepath.Join(r.Repo, "profiles", *sys.ProfileTemplate, name), filepath.Join(profileDir, name)); err != nil {
			return fmt.Errorf("profile template: %w", err)
		}
	}
	st.ProfileTemplate = TemplateRef(r.Repo, *sys.ProfileTemplate)
	return pointAtRelay(filepath.Join(profileDir, "models.yml"), st.Relay.Port)
}

func (r *Runner) effectiveConfig(st *State) (map[string]any, error) {
	out, _, err := st.Jail().Exec([]string{jail.OmpIn, "--profile", jail.ProfileArg, "config", "list", "--json"}, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(out, &cfg); err != nil {
		return nil, fmt.Errorf("omp config list --json: %w", err)
	}
	return cfg, nil
}

var secretKey = regexp.MustCompile(`(?i)(token|secret|password|apikey|api_key|credential)`)

// ConfigValues unwraps `omp config list --json` ({"<dotted key>": {"value"?, "type", "description"}}): a key
// without "value" is unset.
func ConfigValues(cfg map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range cfg {
		if m, ok := v.(map[string]any); ok {
			if val, has := m["value"]; has {
				out[k] = val
			}
		}
	}
	return out
}

func redactConfig(cfg map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range cfg {
		if m, ok := v.(map[string]any); ok && secretKey.MatchString(k) {
			if val, has := m["value"]; has && val != nil && val != "" {
				c := map[string]any{}
				for kk, vv := range m {
					c[kk] = vv
				}
				c["value"] = "<redacted by lmark>"
				v = c
			}
		}
		out[k] = v
	}
	return out
}

// profileHash is profile_sha256 over models.yml, config.yml and the resolved role map, plus profile_files.
func profileHash(j jail.Jail, cfg map[string]any) (string, []any, map[string]any) {
	flat := ConfigValues(cfg)
	mr, _ := flat["modelRoles"].(map[string]any)
	roles := map[string]any{}
	for _, role := range schema.Roles {
		if v, ok := mr[role].(string); ok {
			roles[role] = v
		} else {
			roles[role] = nil
		}
	}
	files := map[string]any{}
	for _, f := range []string{"models.yml", "config.yml"} {
		files[f] = orNil(normalizedSHA256(filepath.Join(j.ProfileDir(), f)))
	}
	c, _ := jcs.Canonicalize(map[string]any{"files": files, "roles": roles})
	sum := sha256.Sum256(c)
	var listing []any
	var paths []string
	_ = filepath.WalkDir(j.Home(), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(j.Home(), p)
		if rel == "tmp" && d.IsDir() {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			paths = append(paths, rel)
		}
		return nil
	})
	sort.Strings(paths)
	for _, rel := range paths {
		p := filepath.Join(j.Home(), rel)
		h, n, err := taskmanifest.SHA256File(p)
		if err != nil {
			listing = append(listing, map[string]any{"path": rel, "sha256": nil, "bytes": nil})
			continue
		}
		listing = append(listing, map[string]any{"path": rel, "sha256": h, "bytes": n})
	}
	return hex.EncodeToString(sum[:]), listing, roles
}

// JailExec runs a program in a run's jail as a herdr terminal (like the agent) and returns the screen and exit
// code; for manual probes of the jail.
func (r *Runner) JailExec(runID string, program []string, limit time.Duration) (string, int64, error) {
	dir := RunDir(runID)
	st, err := LoadState(dir)
	if err != nil {
		return "", -1, err
	}
	j := st.Jail()
	a, err := hc.RunBG(fmt.Sprintf("lm-%s-x%d", st.UID, time.Now().Unix()%100000), "lmark="+st.RunID, j.Root, j.Argv(program))
	if err != nil {
		return "", -1, err
	}
	t := a.Str("address")
	deadline := time.Now().Add(limit)
	var g hc.Answer
	for time.Now().Before(deadline) {
		_, _ = hc.WaitQuiet(t, 30)
		g, _ = hc.Get(t)
		if !g.Live() {
			break
		}
	}
	screen := hc.Read(t)
	if g.Live() {
		g = hc.KillAndWait(t)
	}
	code, _ := g.Int("exit_code")
	_, _ = hc.Rm(t)
	return screen, code, nil
}

// TemplateRef is "<template-id>@<git commit that last changed profiles/<template-id>>" (RFC-0003 section 2), with
// "+dirty" when the template has uncommitted changes.
func TemplateRef(repo, id string) string {
	path := "profiles/" + id
	commit, err := git(repo, "log", "-1", "--format=%H", "--", path)
	if err != nil || commit == "" {
		return id + "@uncommitted"
	}
	if st, _ := git(repo, "status", "--porcelain", "--untracked-files=all", "--", path); st != "" {
		commit += "+dirty"
	}
	return id + "@" + commit
}

// tel is the telemetry of a run, reading the run relay's log and stats.
func (r *Runner) tel(dir string, st *State) Telemetry {
	log, stats := filepath.Join(dir, RelayLogPath), filepath.Join(dir, RelayStatsPath)
	if st != nil && st.Relay != nil {
		log, stats = st.Relay.Log, st.Relay.Stats
	}
	return r.NewTel(log, stats)
}

// lmarkLive refuses while another lmark run's terminal is live (one GPU workload at a time).
func lmarkLive(own string) error {
	_, lm, err := ForeignTerminals(own)
	if err != nil {
		return err
	}
	if len(lm) > 0 {
		return fmt.Errorf("another lmark terminal is live (one GPU workload at a time): %s", strings.Join(lm, ", "))
	}
	return nil
}

// engineIdle refuses while the engine serves requests (read through the run relay's /metrics).
func engineIdle() error {
	c := serving.EngineCounters(10 * time.Second)
	if c == nil {
		return fmt.Errorf("engine /metrics unreadable through the run relay %s", serving.Relay)
	}
	if n := c["vllm:num_requests_running"] + c["vllm:num_requests_waiting"]; n > 0 {
		return fmt.Errorf("the engine is busy with %.0f request(s) from another client (one GPU workload at a time)", n)
	}
	return nil
}

var baseURLLine = regexp.MustCompile(`(?m)^(\s*baseUrl:\s*)http://127\.0\.0\.1:[0-9]+/v1\s*$`)

// pointAtRelay rewrites the provider baseUrl of the jailed profile copy to the run relay.
func pointAtRelay(modelsYML string, port int) error {
	data, err := os.ReadFile(modelsYML)
	if err != nil {
		return err
	}
	if !baseURLLine.Match(data) {
		return fmt.Errorf("%s has no baseUrl: http://127.0.0.1:<port>/v1 line to point at the run relay", modelsYML)
	}
	out := baseURLLine.ReplaceAll(data, []byte("${1}http://127.0.0.1:"+strconv.Itoa(port)+"/v1"))
	return os.WriteFile(modelsYML, out, 0o644)
}

// RelayPlaceholder stands for the run relay's port in profile_sha256, so the key does not change with the port.
const RelayPlaceholder = "http://127.0.0.1:<run relay>/v1"

func normalizedSHA256(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	data = baseURLLine.ReplaceAll(data, []byte("${1}"+RelayPlaceholder))
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
