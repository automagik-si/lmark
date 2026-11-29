// Package gate verifies archived task-1 submissions for RFC-0008.
package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/sandbox"
	"automagik.si/lmark/internal/taskmanifest"
)

const Version = "app-gate/1"
const Evidence = "artifacts/gate"
const verdictFile = "verdict.json"
const servePort = 18201

type Check struct {
	Status   string `json:"status"`
	Observed any    `json:"observed,omitempty"`
	Limit    any    `json:"limit,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

type Verdict struct {
	Version string           `json:"version"`
	Passed  bool             `json:"passed"`
	Checks  map[string]Check `json:"checks"`
}

type Options struct {
	Repo           string
	Task           string
	TaskVersion    string
	RunID          string
	Isolation      string
	Archive        string
	ArchiveSHA256  string
	HiddenFixtures string
	Output         string
	Audit          bool
	RecordSHA256   string
	RunStart       time.Time
	Port           int    // optional private loopback port when the entry declares port 0
	PortRange      [2]int // optional allowed range for the app's declared serve port
}

type verification struct {
	Options
	root              string
	measurements      map[string]*Observation
	cases             []MeasurementCase
	transfer          *TransferObservation
	inspection        *browserInspection
	tc                jail.Toolchain
	chrome            string
	verdict           Verdict
	mu                sync.Mutex
	evidence          map[string]any
	network           networkSummary
	registryTransport http.RoundTripper
}

func HiddenPath() string {
	return os.Getenv("LMARK_HIDDEN_FIXTURES")
}

// RequiredChecks lists the app-gate/1 record contract.
func RequiredChecks() []string {
	names := []string{"archive", "manifest", "sandbox", "runtime", "fixtures", "install", "lock", "dependency_policy", "egress"}
	for _, copy := range []string{"public", "hidden"} {
		names = append(names, copy+".build", copy+".start", copy+".startup_http")
		for _, view := range viewports {
			for _, probe := range []string{"http", "pixels", "console", "data"} {
				names = append(names, fmt.Sprintf("%s.%d.%s", copy, view.w, probe))
			}
		}
	}
	return names
}

// Verify writes a complete, private evidence directory and returns a verdict.
// All required checks must pass. Infrastructure failures stay unverified.
func Verify(ctx context.Context, o Options) (Verdict, error) {
	return verify(ctx, o, nil, nil)
}

func verify(ctx context.Context, o Options, cases []MeasurementCase, measurements map[string]*Observation) (Verdict, error) {
	if !o.Audit {
		o.Audit, o.RecordSHA256 = sealedAuditOptIn(o)
	}
	limit := 30 * time.Minute
	if measurements != nil {
		limit = 60 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(o.Output), 0o700); err != nil {
		return Verdict{}, err
	}
	if _, err := os.Lstat(o.Output); !errors.Is(err, os.ErrNotExist) {
		return Verdict{}, errors.New("gate evidence destination already exists or is inaccessible")
	}
	stage, err := os.MkdirTemp(filepath.Dir(o.Output), ".gate-")
	if err != nil {
		return Verdict{}, err
	}
	defer os.RemoveAll(stage)
	destination := o.Output
	o.Output = stage
	root, err := os.MkdirTemp("/tmp", "lmark-gate-")
	if err != nil {
		return Verdict{}, err
	}
	defer os.RemoveAll(root)
	v := verification{Options: o, root: root, cases: cases, measurements: measurements, verdict: Verdict{Version: Version, Checks: map[string]Check{}},
		evidence: map[string]any{"version": Version, "run": o.RunID, "sandbox_mode": o.Isolation, "archive_sha256": o.ArchiveSHA256,
			"limits": "first-light bubblewrap limits (no CPU, memory, disk or process caps)",
			"network_mechanisms": map[string]string{
				"install": "private network namespace, loopback forwarder, host registry proxy, seccomp and strace process-tree monitor",
				"build":   "private network namespace, seccomp and strace process-tree monitor",
				"serve":   "private network namespace, serve-only Unix bridge, seccomp and strace process-tree monitor",
				"browser": "separate private network namespace, serve-only Unix bridge, CDP pipe, seccomp and strace process-tree monitor",
			}}}
	for _, name := range RequiredChecks() {
		v.verdict.Checks[name] = Check{Status: "skipped", Reason: "a prerequisite did not pass"}
	}
	if err := v.run(ctx); err != nil {
		v.check("sandbox", "unverified", nil, "complete verifier setup", "verifier could not prepare archive or workspace evidence", "metadata.json")
	}
	v.verdict.Passed = true
	for _, check := range v.verdict.Checks {
		v.verdict.Passed = v.verdict.Passed && check.Status == "pass"
	}
	v.evidence["network_counts"] = v.network
	if o.RecordSHA256 != "" {
		v.evidence["record_sha256"] = o.RecordSHA256
	}
	if err := errors.Join(taskmanifest.WriteJSON(filepath.Join(stage, "metadata.json"), v.evidence),
		taskmanifest.WriteJSON(filepath.Join(stage, verdictFile), v.verdict)); err != nil {
		return v.verdict, err
	}
	if o.RecordSHA256 != "" {
		if err := audit.ChecksumBundle(stage, o.RunID, o.RecordSHA256); err != nil {
			return v.verdict, err
		}
	}
	return v.verdict, os.Rename(stage, destination)
}

func (v *verification) check(name, status string, observed, limit any, reason, file string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if file != "" {
		file = Evidence + "/" + file
	}
	v.verdict.Checks[name] = Check{status, observed, limit, reason, file}
}

func (v *verification) result(name string, pass bool, observed, limit any, reason, file string) {
	status := "pass"
	if !pass {
		status = "fail"
	}
	v.check(name, status, observed, limit, reason, file)
}

func (v *verification) metadata(key string, value any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.evidence[key] = value
}

func (v *verification) mergeNetwork(sum networkSummary) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.network.Allowed += sum.Allowed
	v.network.Denied += sum.Denied
	v.network.Gap += sum.Gap
}

func (v *verification) status(name string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.verdict.Checks[name].Status
}

func (v *verification) log(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(v.Output, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

func (v *verification) newJail(name string, browser bool) (jail.Jail, error) {
	tc := v.tc
	if !browser {
		tc.Playwright = nil
	}
	j := jail.Jail{Root: filepath.Join(v.root, name), Toolchain: tc, NewSession: true, PrivateNetwork: true}
	return j, j.Create()
}

func (v *verification) run(ctx context.Context) (err error) {
	if v.Task != "01-viewer" || v.Isolation != "bubblewrap" {
		v.check("sandbox", "unverified", nil, "task 01-viewer in bubblewrap", "unsupported task or sandbox", "metadata.json")
		return nil
	}
	v.tc = jail.DefaultToolchain()
	v.tc.Omp = ""
	if sha, _, err := taskmanifest.SHA256File(v.tc.Lmark); err == nil {
		v.metadata("gate_binary_sha256", sha)
	}
	install, err := v.newJail("install", false)
	if err != nil {
		return err
	}
	if err := v.extract(ctx, install); err != nil {
		return err
	}
	if v.status("archive") != "pass" || v.status("sandbox") != "pass" {
		return nil
	}
	cfg, _, err := app.ReadConfig(install.Work())
	if err != nil {
		v.check("manifest", "fail", nil, "root lmark.json", err.Error(), "")
		return nil
	}
	v.result("manifest", true, true, true, "required commands and local entry validated", "")
	if lo, hi := v.PortRange[0], v.PortRange[1]; hi != 0 && cfg.Port != 0 && (cfg.Port < lo || cfg.Port > hi) {
		v.check("sandbox", "unverified", nil, nil, "declared serve port outside the allowed verifier range", "metadata.json")
		return nil
	}
	if err := v.verifyRuntime(); err != nil {
		v.check("runtime", "unverified", nil, "task runtime digest", err.Error(), "metadata.json")
		return nil
	}
	public, hidden, err := v.fixtures(install.Work())
	if err != nil {
		v.check("fixtures", "unverified", nil, "pinned fixture tree with unique labels for both sets", err.Error(), "metadata.json")
		return nil
	}
	if v.status("fixtures") == "fail" {
		return nil
	}
	v.result("fixtures", true, true, true, "fixture hashes and distinguishing labels verified", "metadata.json")
	if !v.install(ctx, install, cfg) {
		v.egress()
		return nil
	}
	if err := confinedTree(install.Work()); err != nil {
		v.check("install", "fail", nil, 0, "post-install workspace is not confined", "metadata.json")
		v.egress()
		return nil
	}
	if v.measurements != nil {
		if v.network.Gap > 0 || v.network.Denied > 0 {
			return nil
		}
		return v.runMeasurements(ctx, install.Work(), cfg, public, hidden)
	}
	var copies sync.WaitGroup
	for _, item := range []struct {
		name, hiddenPath string
		want, forbid     []string
	}{
		{"public", "", public, hidden}, {"hidden", v.HiddenFixtures, hidden, public},
	} {
		copies.Go(func() { v.copy(ctx, install.Work(), cfg, item.name, item.hiddenPath, item.want, item.forbid) })
	}
	copies.Wait()
	v.egress()
	return nil
}

func (v *verification) egress() {
	switch {
	case v.network.Denied > 0:
		v.check("egress", "fail", v.network.Denied, 0, "denied network attempts observed", "metadata.json")
	case v.network.Gap > 0:
		v.check("egress", "unverified", 0, 0, "observer coverage was incomplete", "metadata.json")
	default:
		v.result("egress", true, 0, 0, "all attempted destinations were permitted", "metadata.json")
	}
}

func (v *verification) extract(ctx context.Context, j jail.Jail) error {
	archive, err := os.Open(v.Archive)
	if err != nil {
		v.check("archive", "unverified", nil, "readable workspace archive", "workspace archive unavailable", "")
		return nil
	}
	defer archive.Close()
	h := sha256.New()
	if _, err := io.Copy(h, archive); err != nil {
		return err
	}
	digest := hex.EncodeToString(h.Sum(nil))
	v.result("archive", digest == v.ArchiveSHA256, digest, v.ArchiveSHA256, "workspace archive SHA-256 compared", "metadata.json")
	if digest != v.ArchiveSHA256 {
		return nil
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}

	// Untrusted extraction never runs with host mounts or a writable path outside its staging jail.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	probe := app.Command(ctx, j, "/bin/true")
	if out, err := probe.CombinedOutput(); err != nil {
		v.check("sandbox", "unverified", nil, "private bubblewrap network namespace",
			"bubblewrap setup failed: "+strings.TrimSpace(string(out)), "metadata.json")
		return nil
	}
	v.result("sandbox", true, true, true, "bubblewrap entered a fresh private network namespace", "metadata.json")
	if err := app.Unpack(ctx, j, archive); err != nil {
		v.check("archive", "fail", digest, v.ArchiveSHA256, "archive extraction failed", "metadata.json")
	} else if err := confinedTree(j.Work()); err != nil {
		v.check("archive", "fail", digest, v.ArchiveSHA256, err.Error(), "metadata.json")
	}
	return nil
}

func confinedTree(root string) error {
	opened, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer opened.Close()
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type().IsRegular() {
			return nil
		}
		if d.Type() != fs.ModeSymlink {
			return errors.New("workspace includes an unsupported special file")
		}
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(relPath(root, filepath.Dir(path)), target)) {
			return errors.New("workspace link leaves the workspace")
		}
		if _, err := opened.Stat(relPath(root, path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("workspace link cannot be resolved within the workspace")
		}
		return nil
	})
}

func relPath(root, path string) string {
	s, _ := filepath.Rel(root, path)
	return s
}

func (v *verification) verifyRuntime() error {
	manifest, lock, err := taskmanifest.Load(v.Repo, v.Task)
	if err != nil {
		return errors.New("task manifest or environment lock unavailable")
	}
	if v.TaskVersion != "" && v.TaskVersion != manifest["task_version"] {
		return errors.New("the archived task version differs from the current task manifest")
	}
	v.metadata("task_version", manifest["task_version"])
	lockedNode, _ := lock["node"].(map[string]any)
	lockedChromium, _ := lock["chromium"].(map[string]any)
	if lockedNode == nil || lockedChromium == nil {
		return errors.New("task lock lacks Node or Chromium pins")
	}
	home, _ := os.UserHomeDir()
	for key, dst := range map[string]*string{"node": &v.tc.NodeDir, "chromium": &v.chrome} {
		pin, _ := lock[key].(map[string]any)
		path, _ := pin["path"].(string)
		if strings.HasPrefix(path, "~/") {
			path = filepath.Join(home, path[2:])
		}
		if path == "" || !filepath.IsAbs(path) {
			return errors.New("task lock has no absolute runtime location")
		}
		*dst = path
	}
	var shell string
	if pin, ok := lockedChromium["headless_shell"].(map[string]any); ok {
		shell, _ = pin["path"].(string)
		if strings.HasPrefix(shell, "~/") {
			shell = filepath.Join(home, shell[2:])
		}
	}
	chromium := v.chrome
	v.tc.Playwright = []string{chromium, shell}
	v.chrome = filepath.Join(jail.PlaywIn, filepath.Base(chromium), "chrome-linux64/chrome")
	live := taskmanifest.EnvironmentLock(v.tc)
	expected, _ := lock["runtime_digest"].(string)
	taskEnv, _ := manifest["environment"].(map[string]any)
	for _, key := range []string{"node", "chromium", "jail", "git", "python3"} {
		v.metadata(key, lock[key])
	}
	v.metadata("runtime_digest", expected)
	v.metadata("observed_runtime_digest", live["runtime_digest"])
	if live["chromium"] == nil {
		return errors.New("pinned Chrome for Testing is missing from the Playwright cache")
	}
	if expected == "" || expected != taskEnv["runtime_digest"] || expected != taskmanifest.RuntimeDigest(lock) || expected != live["runtime_digest"] {
		return errors.New("installed toolchain differs from the task runtime lock")
	}
	v.tc.Playwright = []string{chromium}
	v.result("runtime", true, expected, expected, "pinned toolchain digest verified", "metadata.json")
	return nil
}

func (v *verification) fixtures(work string) (public, hidden []string, err error) {
	if v.HiddenFixtures == "" {
		v.HiddenFixtures = filepath.Join(taskmanifest.MainCheckout(), "tasks", v.Task, "hidden", "fixtures")
	}
	info, err := os.Lstat(v.HiddenFixtures)
	if err != nil || !info.IsDir() {
		return nil, nil, errors.New("hidden fixture directory unavailable")
	}
	if err := confinedTree(v.HiddenFixtures); err != nil {
		return nil, nil, errors.New("hidden fixture tree contains an unsafe entry")
	}
	manifest, _, err := taskmanifest.Load(v.Repo, v.Task)
	if err != nil {
		return nil, nil, errors.New("task manifest unavailable")
	}
	expected, _ := manifest["hidden_set_sha256"].(string)
	listed, err := taskmanifest.Listing(v.HiddenFixtures)
	if err != nil {
		return nil, nil, errors.New("hidden fixture tree unreadable")
	}
	hash := taskmanifest.TreeSHA256(listed)
	v.metadata("hidden_fixtures_sha256", hash)
	// Task 01 originally hashed the containing hidden/ tree, including a
	// reference directory. Verify that pin without exposing or mounting the reference.
	if expected != hash && filepath.Base(v.HiddenFixtures) == "fixtures" {
		listed, err = taskmanifest.Listing(filepath.Dir(v.HiddenFixtures))
		if err == nil {
			hash = taskmanifest.TreeSHA256(listed)
		}
	}
	v.metadata("hidden_set_sha256", hash)
	if hash != expected {
		return nil, nil, errors.New("hidden_set_sha256 does not match the task manifest")
	}
	trusted := filepath.Join(v.Repo, "tasks", v.Task, "starter", "fixtures")
	pub, err := taskmanifest.Listing(trusted)
	if err != nil {
		return nil, nil, errors.New("public fixture tree unreadable")
	}
	submitted, err := taskmanifest.Listing(filepath.Join(work, "fixtures"))
	publicHash := taskmanifest.TreeSHA256(pub)
	v.metadata("public_fixtures_sha256", publicHash)
	if err != nil || taskmanifest.TreeSHA256(submitted) != publicHash {
		v.check("fixtures", "fail", nil, publicHash, "submitted public fixtures differ from the task starter", "metadata.json")
		return nil, nil, nil
	}
	p, err := labels(trusted)
	if err != nil {
		return nil, nil, errors.New("public fixture result labels unreadable")
	}
	h, err := labels(v.HiddenFixtures)
	if err != nil {
		return nil, nil, errors.New("hidden fixture result labels unreadable")
	}
	public, hidden = distinct(p, h), distinct(h, p)
	if len(public) == 0 || len(hidden) == 0 {
		return nil, nil, errors.New("fixture pair has no distinguishing labels for both sets")
	}
	v.metadata("public_only_label_sha256", labelDigests(public))
	v.metadata("hidden_only_label_sha256", labelDigests(hidden))
	return public, hidden, nil
}

func labels(root string) (map[string]bool, error) {
	known := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "results"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() != "result.json" || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var r struct {
			System struct {
				Name string `json:"display_name"`
			} `json:"system"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		if name := normalizeText(r.System.Name); name != "" {
			known[name] = true
		}
		return nil
	})
	return known, err
}

func distinct(a, b map[string]bool) []string {
	var names []string
	for n := range a {
		if !b[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

func labelDigests(labels []string) []string {
	hashes := make([]string, 0, len(labels))
	for _, name := range labels {
		digest := sha256.Sum256([]byte(name))
		hashes = append(hashes, hex.EncodeToString(digest[:]))
	}
	return hashes
}

func (v *verification) tracePhase(p *process, name string, policy socketPolicy) {
	if p.policy != nil {
		p.policy.Network = policy.audit()
		if policy.browser {
			v.metadata(name+"_integrity_policy", *p.policy)
		} else if err := audit.Collect(p.trace, filepath.Join(v.Output, name+".audit.jsonl"), *p.policy); err != nil {
			v.metadata(name+"_integrity_error", "could not write complete phase spool")
		}
	}
	out, err := v.log(name + ".network.log")
	if err != nil {
		v.mergeNetwork(networkSummary{Gap: 1})
		return
	}
	sum := inspectTrace(p.trace, name, policy, out)
	if err := out.Close(); err != nil {
		sum.Gap++
	}
	v.mergeNetwork(sum)
	v.metadata(name+"_process_network", sum)
}

func (v *verification) start(ctx context.Context, j jail.Jail, phase string, out io.Writer, argv, setup []string, extra ...*os.File) (*process, error) {
	var policy *audit.Policy
	if v.Audit || phase == "install" {
		if err := audit.OutsideMounts(v.Output, j, setup); err != nil {
			v.mergeNetwork(networkSummary{Gap: 1})
			v.metadata(phase+"_integrity_error", "spool would overlap the sandbox mounts")
			return nil, err
		}
		actor := "contestant"
		if strings.HasSuffix(phase, ".browser") {
			actor = "browser-observer"
		}
		prefix := "gate."
		if v.measurements != nil {
			prefix = "probe."
		}
		p := audit.ForJail(j, v.RunID, prefix+phase, actor, argv[0],
			audit.SocketPolicy{Browser: actor == "browser-observer"}, setup)
		policy = &p
	}
	p, err := startProcess(j, filepath.Join(v.root, "trace"), phase, out, argv, setup, policy, extra...)
	if err != nil {
		v.mergeNetwork(networkSummary{Gap: 1})
		if policy != nil {
			v.metadata(phase+"_integrity_error", "monitored process failed to start")
		}
		return nil, err
	}
	if err := p.ready(ctx); err != nil {
		p.stop()
		v.mergeNetwork(networkSummary{Gap: 1})
		if policy != nil {
			v.metadata(phase+"_integrity_error", "monitored sandbox did not report ready")
		}
		return nil, err
	}
	network, err := sandbox.ObserveNetwork(p.pid.Pid)
	if err != nil {
		v.metadata(phase+"_kernel_network", map[string]any{"missing": err.Error()})
	} else {
		v.metadata(phase+"_kernel_network", network)
	}
	return p, nil
}

func (v *verification) command(ctx context.Context, j jail.Jail, phase string, out io.Writer, argv, setup []string, policy socketPolicy) (elapsed float64, status string, exit any) {
	since := time.Now()
	p, err := v.start(ctx, j, phase, out, argv, setup)
	if err != nil {
		return time.Since(since).Seconds(), "unverified", nil
	}
	defer func() { p.stop(); v.tracePhase(p, phase, policy) }()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.Canceled) {
			return time.Since(since).Seconds(), "unverified", nil
		}
		return time.Since(since).Seconds(), "fail", nil
	case <-p.done:
		if p.err == nil {
			return time.Since(since).Seconds(), "pass", 0
		}
		var e *exec.ExitError
		if errors.As(p.err, &e) {
			return time.Since(since).Seconds(), "fail", e.ExitCode()
		}
		return time.Since(since).Seconds(), "unverified", nil
	}
}

func (v *verification) install(ctx context.Context, j jail.Jail, cfg app.Config) bool {
	lock, err := readPackageLock(j.Work())
	if err != nil {
		const limit = "resolved, unchanged lockfile or empty graph"
		var unsupported *unsupportedLockError
		if errors.As(err, &unsupported) {
			v.check("lock", "unverified", unsupported.filename, limit, err.Error(), "")
		} else {
			v.check("lock", "fail", nil, limit, err.Error(), "")
		}
		return false
	}
	v.metadata("lock_before", lock)
	if err := lock.sources(); err != nil {
		v.check("dependency_policy", "fail", nil, "npm registry or local workspace", err.Error(), "metadata.json")
		return false
	}
	v.result("dependency_policy", true, true, true, "locked sources allowed and npm package denylist is empty", "metadata.json")
	if err := stripDependencies(j.Work(), filepath.Join(v.root, "preinstalled")); err != nil {
		v.check("install", "unverified", nil, 0, "could not clear preinstalled dependency trees", "metadata.json")
		return false
	}
	log, err := v.log("install.log")
	if err != nil {
		v.check("install", "unverified", nil, 0, "install log unavailable", "")
		return false
	}
	defer log.Close()
	proxyLog, err := v.log("registry.network.log")
	if err != nil {
		v.check("install", "unverified", nil, 0, "registry log unavailable", "")
		return false
	}
	socket := filepath.Join(v.root, "registry.sock")
	evidencePhase := "gate.install"
	if v.measurements != nil {
		evidencePhase = "probe.install"
	}
	evidence, err := openRegistryEvidence(v.Output, v.RunID, evidencePhase, false)
	if err != nil {
		proxyLog.Close()
		v.check("install", "unverified", nil, 0, "registry evidence stream unavailable", "registry.network.log")
		return false
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		proxyLog.Close()
		evidence.close()
		v.check("install", "unverified", nil, 0, "registry proxy could not start", "registry.network.log")
		return false
	}
	provenance := SupplyReport{Archive: v.ArchiveSHA256}
	evidence.localHooks(j.Work(), lock, &provenance)
	evidence.bindLock(lock)
	proxy := serveRegistryWith(listener, proxyLog, evidence, v.registryTransport)

	port := proxyPort
	if v.Port != 0 {
		port = v.Port + 1
	}
	phase, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	elapsed, status, exit := v.command(phase, j, "install", log, []string{jail.LmarkIn, "gate-worker", "install", strconv.Itoa(port), cfg.Install},
		[]string{"--ro-bind", socket, registrySocket,
			"--setenv", "npm_config_registry", app.LoopbackURL(port) + "/",
			"--setenv", "npm_config_replace_registry_host", "npmjs",
			"--setenv", "npm_config_audit", "false", "--setenv", "npm_config_fund", "false",
			"--setenv", "npm_config_update_notifier", "false",
		}, socketPolicy{tcp: []int{port}, unix: []string{registrySocket}})
	stopErr := proxy.stopAccepting()
	registryErrors := evidence.contestantErrors
	provenance.observedExec = audit.NPMExecutions(filepath.Join(v.root, "trace", "install"), jail.LmarkIn)
	provenanceCtx, cancelProvenance := context.WithTimeout(ctx, 2*time.Minute)
	provenanceErr := proxy.writeSupplyFindings(provenanceCtx, lock, &provenance, v.RunStart)
	cancelProvenance()
	sum, fetched, err := proxy.close()
	if err != nil || stopErr != nil {
		sum.Gap++
	}
	if provenanceErr != nil {
		v.metadata("registry_provenance_error", "could not write private provenance report")
	}
	v.mergeNetwork(sum)
	v.metadata("registry_network", sum)
	v.metadata("verified_registry_tarballs", len(fetched))
	v.metadata("install_seconds", elapsed)
	if status == "fail" && registryErrors > 0 && sum.Denied == 0 {
		v.check("install", "unverified", exit, 0, "registry unavailable or transfer incomplete during install", RegistryLog)
		v.check("lock", "unverified", nil, "complete registry fetch evidence", "install observer or registry failed", RegistrySummary)
		return false
	}
	v.check("install", status, exit, 0, "declared install exit status", "install.log")

	after, err := readPackageLock(j.Work())
	if err != nil {
		v.check("lock", "fail", nil, "unchanged lockfile", err.Error(), "metadata.json")
		return false
	}
	v.metadata("lock_after", after)
	if lock.Path != after.Path || lock.Format != after.Format || lock.SHA256 != after.SHA256 {
		v.check("lock", "fail", nil, "unchanged lockfile", "install changed the submitted lock", "metadata.json")
		return false
	}
	if status != "pass" {
		return false
	}
	graph, err := after.verify(j.Work(), fetched)
	if err != nil {
		v.check("lock", "fail", nil, "installed dependency graph matches the lock", err.Error(), "metadata.json")
		return false
	}
	if after.Format == "empty" && sum.Allowed+sum.Denied != 0 {
		v.check("lock", "fail", sum.Allowed+sum.Denied, 0, "lock-free install attempted registry fetches", "registry.network.log")
		return false
	}
	v.metadata("verified_installed_graph", graph)
	v.result("lock", true, after.Format, "unchanged lock with matching install, or empty graph", "post-install dependency graph verified", "metadata.json")
	return true
}

func (v *verification) copy(ctx context.Context, snapshot string, cfg app.Config, name, hiddenPath string, want, forbid []string) {
	j, mounts, ok := v.buildCopy(ctx, snapshot, cfg, name, hiddenPath)
	if ok {
		v.serve(ctx, j, cfg, name, mounts, want, forbid)
	}
}

func (v *verification) buildCopy(ctx context.Context, snapshot string, cfg app.Config, name, hiddenPath string) (jail.Jail, []string, bool) {
	j, err := v.newJail(name, false)
	if err != nil {
		v.check(name+".build", "unverified", nil, 0, "could not prepare copy", "")
		return j, nil, false
	}
	clone := exec.CommandContext(ctx, "cp", "-a", "--reflink=auto", snapshot+"/.", j.Work())
	if err := clone.Run(); err != nil {
		v.check(name+".build", "unverified", nil, 0, "could not clone post-install snapshot", "")
		return j, nil, false
	}

	var mounts []string
	if hiddenPath != "" {
		fixtures := filepath.Join(j.Work(), "fixtures")
		if err := os.Rename(fixtures, filepath.Join(v.root, "hidden-original-fixtures")); err != nil && !errors.Is(err, os.ErrNotExist) {
			v.check(name+".build", "unverified", nil, 0, "could not replace the complete fixture tree", "")
			return j, nil, false
		}
		if err := os.Mkdir(fixtures, 0o755); err != nil {
			v.check(name+".build", "unverified", nil, 0, "could not prepare fixture mount point", "")
			return j, nil, false
		}
		mounts = []string{"--ro-bind", hiddenPath, jail.WorkIn + "/fixtures"}
	}
	var output io.Writer = io.Discard
	if hiddenPath == "" {
		log, err := v.log(name + ".build.log")
		if err != nil {
			v.check(name+".build", "unverified", nil, 0, "build log unavailable", "")
			return j, nil, false
		}
		defer log.Close()
		output = log
	}
	build, cancel := context.WithTimeout(ctx, 10*time.Minute)
	elapsed, status, exit := v.command(build, j, name+".build", output, []string{"/bin/bash", "-c", cfg.Build}, mounts, socketPolicy{})
	cancel()
	v.metadata(name+"_build_seconds", elapsed)
	v.check(name+".build", status, exit, 0, "declared offline build exit status", "metadata.json")
	return j, mounts, status == "pass"
}

func unixSocket(path string) (*os.File, error) {
	const oPath = 0x200000
	f, err := os.OpenFile(path, oPath|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || st.Mode()&os.ModeSocket == 0 {
		f.Close()
		return nil, errors.New("expected a Unix socket")
	}
	return f, nil
}

func safeTransport(socket string) *http.Transport {
	return &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		f, err := unixSocket(socket)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	}}
}

func (v *verification) serve(ctx context.Context, j jail.Jail, cfg app.Config, name string, mounts []string, want, forbid []string) {
	port := cfg.Port
	if port == 0 {
		port = servePort
		if v.Port != 0 {
			port = v.Port
		}
	}
	var output io.Writer = io.Discard
	if name == "public" {
		log, err := v.log(name + ".serve.log")
		if err != nil {
			v.check(name+".start", "unverified", nil, true, "serve log unavailable", "")
			return
		}
		defer log.Close()
		output = log
	}
	start, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	began := time.Now()
	p, err := v.start(start, j, name+".serve", output, []string{jail.LmarkIn, "preview-serve", strconv.Itoa(port),
		strconv.FormatBool(cfg.Port == 0), cfg.Serve}, mounts)
	if err != nil {
		v.check(name+".start", "unverified", nil, true, "offline serve sandbox could not start", "metadata.json")
		return
	}
	defer func() { p.stop(); v.tracePhase(p, name+".serve", socketPolicy{tcp: []int{port}}) }()
	socket := filepath.Join(j.Home(), app.BridgeName)
	tr := safeTransport(socket)
	defer tr.CloseIdleConnections()
	origin := app.LoopbackURL(port)
	code, err := app.WaitEntry(start, origin+cfg.Entry, tr, p.done)
	elapsed := time.Since(began).Seconds()
	v.metadata(name+"_startup_seconds", elapsed)
	v.result(name+".start", err == nil, elapsed, startLimit.Seconds(), "entry readiness from command launch", "metadata.json")
	if err != nil {
		return
	}
	v.result(name+".startup_http", code == 200, code, 200, "direct startup GET status", "metadata.json")
	if code != 200 {
		return
	}
	if v.transfer != nil {
		view := v.transfer.Viewport
		v.view(ctx, socket, name, port, cfg.Entry, viewport{view.Width, view.Height}, want, nil)
		return
	}
	if v.inspection != nil {
		view := v.inspection.view
		v.view(ctx, socket, name, port, cfg.Entry, viewport{view.Width, view.Height}, want, nil)
		return
	}
	var browsers sync.WaitGroup
	for _, view := range viewports {
		browsers.Go(func() { v.view(ctx, socket, name, port, cfg.Entry, view, want, forbid) })
	}
	browsers.Wait()
	select {
	case <-p.done:
		v.result(name+".start", false, elapsed, startLimit.Seconds(), "serve exited during the browser checks", "metadata.json")
	default:
	}
}
