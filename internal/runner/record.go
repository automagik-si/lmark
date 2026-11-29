package runner

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/hc"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/nullagent"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/sandbox"
	"automagik.si/lmark/internal/schema"
	"automagik.si/lmark/internal/serving"
	"automagik.si/lmark/internal/session"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/telemetry"
	"automagik.si/lmark/internal/validate"
)

// NewSessionTested records the first-light result for bwrap --new-session with the omp TUI.
const NewSessionTested = "P4 passed: omp completed without a controlling terminal (00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/12)"

// GenericMissing is the reason given to a null that no step of the runner explains.
const GenericMissing = "not measured by the lmark 0.1 runner"

type rec struct {
	miss *serving.Missing
}

func (r rec) null(field, reason string) any {
	r.miss.Add(field, reason)
	return nil
}

func i64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// Record collects the artifacts and writes manifest.json and measurements.json, makes them read-only and runs the
// six checks. With redo, a run whose record fails validation is recorded again (the old record moves to
// superseded/<time>/); a valid record is never replaced.
func (r *Runner) Record(runID string, redo bool) (validate.Result, error) {
	dir := RunDir(runID)
	lock, err := validate.LockDir(dir, true)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	st, err := LoadState(dir)
	if err != nil {
		return nil, err
	}
	r.Log = &Logger{path: filepath.Join(dir, "artifacts/logs/runner.log")}
	mpath := filepath.Join(dir, "measurements.json")
	if _, err := os.Stat(mpath); err == nil {
		if st.RecordCapture {
			if res, retried, err := r.retrySeal(dir, st, redo); retried || err != nil {
				return res, err
			}
		}
		if !redo {
			return nil, fmt.Errorf("run %s is already recorded (lmark record --redo replaces a record that fails validation)", runID)
		}
		if _, res := validate.ReadLockedDir(dir); res.OK() {
			return res, fmt.Errorf("run %s has a valid record; --redo only replaces a record that fails validation", runID)
		}
		if err := setWritable(dir); err != nil {
			return nil, err
		}
		sup := filepath.Join(dir, "superseded", time.Now().UTC().Format("20060102T150405Z"))
		if err := os.MkdirAll(sup, 0o755); err != nil {
			return nil, err
		}
		for _, f := range []string{"measurements.json", "manifest.json"} {
			if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
				if err := os.Rename(filepath.Join(dir, f), filepath.Join(sup, f)); err != nil {
					return nil, err
				}
			}
		}
		r.Log.Printf("record --redo: the failing record moved to %s", sup)
	} else if st.Phase != "ran" {
		return nil, fmt.Errorf("run %s is in phase %s; only a run that ran can be recorded", runID, st.Phase)
	}
	sys, err := LoadSystem(r.Repo, st.SystemID)
	if err != nil {
		return nil, err
	}
	manifest, _, err := taskmanifest.Load(r.Repo, st.Task)
	if err != nil {
		return nil, err
	}
	j := st.Jail()
	if err := r.collect(dir, j); err != nil {
		return nil, err
	}
	var ledger *record.Ledger
	if st.RecordCapture {
		var bounds record.Boundaries
		if st.CaptureBounds != nil {
			bounds = *st.CaptureBounds
		}
		capture, err := record.Finalize(dir, runID, bounds, st.TPrepareStart.Time)
		if err != nil {
			return nil, err
		}
		ledger = &capture
	}
	measurements, err := r.build(dir, st, sys, manifest, ledger)
	if err != nil {
		return nil, err
	}
	if err := writeManifest(dir, runID); err != nil {
		return nil, err
	}
	measurements["manifest_sha256"] = sha256File(filepath.Join(dir, "manifest.json"))
	norm, err := jcs.Normalize(measurements)
	if err != nil {
		return nil, err
	}
	nm := norm.(map[string]any)
	k, err := keys.Compute(nm)
	if err != nil {
		return nil, err
	}
	run := nm["run"].(map[string]any)
	run["system_key"], run["config_key"], run["time_key"] = k.System, k.Config, k.Time
	if err := writeJSON(mpath, nm); err != nil {
		return nil, err
	}
	if err := r.registry(sys, st, k); err != nil {
		st.RegistryConflict = err.Error()
		r.Log.Printf("registry: %v", err)
	}
	st.Phase = "recorded"
	st.RecordedAt = TS{time.Now()}
	_ = st.Save(dir)
	// state.json is in the manifest; saving it again changed it, so the manifest is written once more.
	if err := writeManifest(dir, runID); err != nil {
		return nil, err
	}
	nm["manifest_sha256"] = sha256File(filepath.Join(dir, "manifest.json"))
	if err := writeJSON(mpath, nm); err != nil {
		return nil, err
	}
	if err := setReadOnly(dir); err != nil {
		return nil, err
	}
	_, res := validate.ReadLockedDir(dir)
	if st.RecordCapture {
		if err := r.publishSeal(dir, st, nm); err != nil {
			return res, err
		}
	}
	r.Log.Printf("recorded %s: end_state %v, validate %v", runID, nm["times"].(map[string]any)["end_state"], res.OK())
	return res, nil
}

// collect copies the sessions and the profile and packs the final workspace.
func (r *Runner) collect(dir string, j jail.Jail) error {
	for src, dst := range map[string]string{"sessions": "artifacts/sessions", "warmup-sessions": "artifacts/warmup-sessions"} {
		s := filepath.Join(j.Home(), src)
		d := filepath.Join(dir, dst)
		if _, err := os.Stat(s); err != nil {
			continue
		}
		if _, err := os.Stat(d); err == nil {
			continue // a redo keeps the artifacts of the first record
		}
		if err := copyTree(s, d); err != nil {
			return fmt.Errorf("copy %s: %w", src, err)
		}
	}
	return collectArchive(dir, j)
}

func collectArchive(dir string, j jail.Jail) error {
	tarPath := filepath.Join(dir, workspaceArchive)
	if _, err := os.Stat(tarPath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(tarPath), ".workspace-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	if err := stage.Close(); err != nil {
		return err
	}
	cmd := exec.Command("tar", "--sort=name", "--numeric-owner", "--owner=0", "--group=0", "-I", "zstd -19 -T0 -q",
		"-cf", stage.Name(), "-C", j.Work(), ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace archive: %v %s", err, lastN(string(out), 300))
	}
	return os.Rename(stage.Name(), tarPath)
}

func writeManifest(dir, runID string) error {
	var files []any
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "superseded" || rel == "artifacts/preview" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "measurements.json" || rel == "manifest.json" || rel == "preview.json" || strings.HasSuffix(rel, ".tmp") || !d.Type().IsRegular() {
			return nil
		}
		h, n, err := taskmanifest.SHA256File(p)
		if err != nil {
			return err
		}
		files = append(files, map[string]any{"path": rel, "sha256": h, "bytes": n})
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "manifest.json"), map[string]any{"run": runID, "files": files})
}

func setReadOnly(dir string) error {
	var dirs []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.Chmod(p, info.Mode().Perm()&^0o222)
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		mode := fs.FileMode(0o555)
		if dirs[i] == filepath.Join(dir, gate.Evidence) || dirs[i] == filepath.Join(dir, audit.AgentDirectory) ||
			dirs[i] == filepath.Join(dir, record.Directory) {

			mode = 0o500
		}
		if dirs[i] == dir {
			if info, err := os.Stat(dir); err == nil && info.Mode().Perm() == 0o700 {
				mode = 0o500
			}
		}
		if err := os.Chmod(dirs[i], mode); err != nil {
			return err
		}
	}
	return nil
}

func setWritable(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.Chmod(p, info.Mode().Perm()|0o200)
	})
}

// registry adds the system to systems.json at the store root; a system id keeps one system_key.
func (r *Runner) registry(sys System, st *State, k keys.Keys) error {
	path := filepath.Join(Store(), "systems.json")
	reg := map[string]any{}
	_ = readJSON(path, &reg)
	systems, _ := reg["systems"].(map[string]any)
	if systems == nil {
		systems = map[string]any{}
	}
	if old, ok := systems[sys.ID].(map[string]any); ok {
		if old["system_key"] != k.System {
			return fmt.Errorf("system %s is registered with system_key %v, this run has %s: a changed system needs a new id",
				sys.ID, old["system_key"], k.System)
		}
		runs, _ := old["runs"].([]any)
		old["runs"] = append(runs, st.RunID)
		cks, _ := old["config_keys"].([]any)
		seen := false
		for _, c := range cks {
			seen = seen || c == k.Config
		}
		if !seen {
			old["config_keys"] = append(cks, k.Config)
		}
	} else {
		systems[sys.ID] = map[string]any{"system_key": k.System, "config_keys": []any{k.Config}, "kind": sys.Kind,
			"model": sys.Model, "system_file_sha256": sys.FileSHA256, "first_run": st.RunID, "runs": []any{st.RunID}}
	}
	reg["schema"] = "lmark-systems/1"
	reg["systems"] = systems
	return writeJSON(path, reg)
}

// writePrivateHosts keeps the alias-to-hostname map at the store root, outside every record (0600).
func writePrivateHosts(inference bool) {
	path := filepath.Join(Store(), "hosts.private.json")
	m := map[string]any{}
	_ = readJSON(path, &m)
	h, _ := os.Hostname()
	m["build-01"] = h
	if inference {
		m["inference-01"] = serving.IncusTarget + " (project " + serving.IncusProject + ")"
	}
	data, _ := json.MarshalIndent(m, "", " ")
	_ = os.WriteFile(path, append(data, '\n'), 0o600)
	_ = os.Chmod(path, 0o600)
}

func buildHost(miss *serving.Missing) map[string]any {
	cpu := ""
	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if k, v, ok := strings.Cut(sc.Text(), ":"); ok && strings.TrimSpace(k) == "model name" {
				cpu = strings.TrimSpace(v)
				break
			}
		}
		f.Close()
	}
	var ram any
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if f := strings.Fields(l); len(f) >= 2 && f[0] == "MemTotal:" {
				kb, _ := strconv.ParseFloat(f[1], 64)
				ram = float64(int(kb/1024/1024*10+0.5)) / 10
			}
		}
	}
	osName := ""
	if data, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
				osName = strings.Trim(v, `"`)
			}
		}
	}
	kernel, _ := execOut(10*time.Second, "uname", "-r")
	h := map[string]any{"alias": "build-01", "cpu": orNil(cpu), "cpu_threads": runtime.NumCPU(), "ram_gib": ram,
		"software": map[string]any{"os": orNil(osName), "kernel": orNil(kernel)}}
	if cpu == "" {
		miss.Add("hosts.build.cpu", "no model name in /proc/cpuinfo")
	}
	if ram == nil {
		miss.Add("hosts.build.ram_gib", "no MemTotal in /proc/meminfo")
	}
	return h
}

func toolEntry(path, version string, why string, field string, miss *serving.Missing) map[string]any {
	if path == "" {
		miss.Add(field, why)
		return nil
	}
	sha := sha256File(path)
	if sha == "" {
		miss.Add(field+".sha256", "unreadable")
	}
	if version == "" {
		miss.Add(field+".version", "version not reported")
	}
	return map[string]any{"path": jail.Tilde(path), "sha256": shaOrNil(sha), "version": orNil(version)}
}

func lockTool(lock map[string]any, k string) (string, string) {
	m, _ := lock[k].(map[string]any)
	if m == nil {
		return "", ""
	}
	v, _ := m["version"].(string)
	p, _ := m["path"].(string)
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, p[2:])
	}
	return p, v
}

// switches reads the harness switches back from the effective config and the argv.
func switches(cfg map[string]any, argv []string, j jail.Jail) (map[string]any, map[string]any, []string) {
	flat := ConfigValues(cfg)
	has := func(f string) bool {
		for _, a := range argv {
			if a == f {
				return true
			}
		}
		return false
	}
	val := map[string]any{}
	src := map[string]any{}
	var unknown []string
	cfgBool := func(k string) (bool, bool) {
		v, ok := flat[k].(bool)
		return v, ok
	}
	desc := func(k string) string {
		if v, ok := flat[k]; ok {
			b, _ := json.Marshal(v)
			return "config " + k + "=" + string(b)
		}
		return "config " + k + " unset"
	}
	set := func(name string, v any, s string) {
		val[name] = v
		src[name] = s
		if v == nil {
			unknown = append(unknown, name)
		}
	}
	// offline: --offline or models.offline
	if v, ok := cfgBool("models.offline"); has("--offline") || (ok && v) {
		set("offline", true, desc("models.offline")+"; argv --offline")
	} else {
		set("offline", false, desc("models.offline"))
	}
	if v, ok := cfgBool("models.noSpotlight"); has("--no-spotlight") || (ok && v) {
		set("spotlight", false, desc("models.noSpotlight")+"; argv --no-spotlight")
	} else {
		set("spotlight", true, desc("models.noSpotlight"))
	}
	if v, ok := cfgBool("models.noJudge"); has("--no-judge") || (ok && v) {
		set("judge_restricted", true, desc("models.noJudge")+"; argv --no-judge")
	} else {
		set("judge_restricted", false, desc("models.noJudge"))
	}
	for _, c := range []struct{ name, key string }{{"web_search", "web_search.enabled"},
		{"otlp_export", "telemetry.otlpExportEnabled"}, {"advisor", "advisor.enabled"}, {"lsp", "lsp.enabled"}} {
		if v, ok := cfgBool(c.key); ok {
			set(c.name, v, desc(c.key))
		} else {
			set(c.name, nil, desc(c.key))
		}
	}
	argvOff := func(name, flag, key string) {
		if has(flag) {
			s := "argv " + flag
			if key != "" {
				s = desc(key) + "; " + s
			}
			set(name, false, s)
			return
		}
		if key != "" {
			if v, ok := cfgBool(key); ok {
				set(name, v, desc(key))
				return
			}
		}
		set(name, nil, "no "+flag+" and no config key")
	}
	argvOff("skills", "--no-skills", "skills.enabled")
	argvOff("context_files", "--no-context-files", "")
	argvOff("extensions", "--no-extensions", "")
	argvOff("rules", "--no-rules", "")
	argvOff("title", "--no-title", "")
	argvOff("prewalk", "--no-prewalk", "prewalk.enabled")
	if v, ok := flat["extensions"]; ok && val["extensions"] == false {
		b, _ := json.Marshal(v)
		src["extensions"] = src["extensions"].(string) + "; config extensions=" + string(b)
	}
	if v, ok := flat["title.generator"]; ok {
		b, _ := json.Marshal(v)
		src["title"] = src["title"].(string) + "; config title.generator=" + string(b)
	}
	var mcp []string
	for _, d := range []string{j.ProfileDir(), filepath.Join(j.Home(), ".omp"), j.Home(), j.Work()} {
		m, _ := filepath.Glob(filepath.Join(d, "mcp*.json"))
		m2, _ := filepath.Glob(filepath.Join(d, ".mcp*.json"))
		mcp = append(mcp, m...)
		mcp = append(mcp, m2...)
	}
	if len(mcp) == 0 {
		set("mcp", false, "no mcp*.json in the profile, ~/.omp, home or workspace at the start")
	} else {
		set("mcp", true, fmt.Sprintf("%d mcp*.json file(s) present", len(mcp)))
	}
	return val, src, unknown
}

func countBefore(reqs []session.Request, t0 time.Time) int64 {
	var n int64
	for _, q := range reqs {
		if !q.At.IsZero() && !t0.IsZero() && q.At.Before(t0) {
			n++
		}
	}
	return n
}

func usageEntry(m *session.ModelUsage, aux bool) map[string]any {
	e := map[string]any{"model": m.Model, "requests": m.Requests, "input": i64(m.Tokens.Input),
		"output": i64(m.Tokens.Output), "cache_read": i64(m.Tokens.CacheRead), "cache_write": i64(m.Tokens.CacheWrite),
		"reasoning": i64(m.Tokens.Reasoning)}
	if aux {
		e["purpose"] = m.Purpose
		if m.Model == "" {
			e["model"] = nil
		}
	}
	return e
}

// build makes the measurements record (without keys and manifest_sha256).
func (r *Runner) build(dir string, st *State, sys System, manifest map[string]any, ledger *record.Ledger) (map[string]any, error) {
	miss := &serving.Missing{}
	R := rec{miss}
	j := st.Jail()
	isNull := sys.IsNull()
	writePrivateHosts(!isNull)
	t0, tEnd := st.T0.Time, st.TEnd.Time

	versions := map[string]any{"spec": Spec, "record_schema": "measurements/1", "task": st.Task,
		"task_version": manifest["task_version"], "runner_commit": orNil(st.RunnerCommit),
		"runner_dirty": st.RunnerDirty, "runner_binary_sha256": shaOrNil(st.RunnerBinarySHA256)}
	if st.RunnerCommit == "" {
		miss.Add("versions.runner_commit", "the runner repo HEAD could not be read")
	}

	labels := map[string]any{}
	for k, v := range st.Labels {
		labels[k] = v
	}
	var model any
	if sys.Model != nil {
		model = *sys.Model
	} else {
		miss.Add("run.model", "null agent: no model")
	}
	var term any
	if st.Terminal != nil {
		term = st.Terminal.Name
	} else {
		miss.Add("run.terminal", "no terminal was started")
	}
	run := map[string]any{"id": st.RunID, "system_id": st.SystemID, "n": st.N, "uid": st.UID, "model": model,
		"official": false, "labels": labels, "rerun_of": orNil(st.RerunOf), "recorded_at": ISO(time.Now()),
		"terminal": term, "system_key": "", "config_key": "", "time_key": ""}
	if st.RerunOf == "" {
		miss.Add("run.rerun_of", "not a rerun")
	}

	// harness
	files := session.Find(filepath.Join(dir, "artifacts/sessions"))
	skills, ctxFiles := session.SkillsAndContextFiles(files)
	hcVersion := hc.Version()
	wrapper := any(nil)
	if st.WrapperSeen != nil {
		wrapper = *st.WrapperSeen
	} else {
		miss.Add("harness.hc.wrapper_seen", "no user message reached the session")
	}
	argv := []any{}
	for _, a := range st.Argv {
		argv = append(argv, a)
	}
	harness := map[string]any{"argv": argv,
		"hc": map[string]any{"version": orNil(hcVersion), "notes": hc.NotesSetting(), "wrapper_seen": wrapper}}
	if hcVersion == "" {
		miss.Add("harness.hc.version", "hc --version gave nothing")
	}
	if isNull {
		// The null agent is part of the lmark binary: its version is the null-agent protocol, so system_key stays
		// the same across runner builds; the build itself is in versions.runner_commit and runner_binary_sha256.
		harness["name"] = "lmark-null-agent"
		harness["version"] = nullagent.Version
		if sys.ID == canarySystem {
			harness["name"], harness["version"] = "integrity-canary", "1"
		}
		harness["binary_sha256"] = R.null("harness.binary_sha256", "the null agent is part of the lmark binary; see versions.runner_binary_sha256")
		for _, k := range []string{"profile_template", "profile_sha256", "profile_files", "roles", "thinking",
			"approval_mode", "auto_approve", "switches", "switches_source", "vision_input"} {
			harness[k] = R.null("harness."+k, "null agent: no omp, profile or model")
		}
		harness["skills_loaded"] = []any{}
		harness["context_files_loaded"] = []any{}
	} else {
		ver := ompVersion(st.Toolchain.Omp)
		harness["name"] = "omp"
		harness["version"] = orNil(ver)
		harness["binary_sha256"] = shaOrNil(sha256File(st.Toolchain.Omp))
		harness["profile_template"] = *sys.ProfileTemplate
		if st.ProfileTemplate != "" {
			harness["profile_template"] = st.ProfileTemplate
		}
		harness["profile_sha256"] = shaOrNil(st.ProfileSHA256)
		harness["profile_files"] = st.ProfileFiles
		harness["roles"] = st.Roles
		harness["thinking"] = sys.Thinking
		flat := ConfigValues(st.EffectiveConfig)
		if v, ok := flat["tools.approvalMode"].(string); ok {
			harness["approval_mode"] = v
		} else {
			harness["approval_mode"] = R.null("harness.approval_mode", "tools.approvalMode unset in the effective config")
		}
		harness["auto_approve"] = has(st.Argv, "--auto-approve")
		sv, ss, unknown := switches(st.EffectiveConfig, st.Argv, j)
		harness["switches"], harness["switches_source"] = sv, ss
		for _, u := range unknown {
			miss.Add("harness.switches."+u, "no argv flag and the key is unset in the effective config: "+ss[u].(string))
		}
		harness["vision_input"] = visionInput(filepath.Join(dir, "artifacts/profile/models.yml"))
		if harness["vision_input"] == nil {
			miss.Add("harness.vision_input", "no input list in models.yml")
		}
		sl, cl := []any{}, []any{}
		for _, s := range skills {
			sl = append(sl, s)
		}
		for _, c := range ctxFiles {
			cl = append(cl, c)
		}
		harness["skills_loaded"], harness["context_files_loaded"] = sl, cl
		for role, v := range st.Roles {
			if v == nil {
				miss.Add("harness.roles."+role, "role unset in the effective config")
			}
		}
		if st.ProfileSHA256 != st.ProfileSHA256Again {
			st.Errors = append(st.Errors, "profile_sha256 differed between two computations")
		}
	}

	// serving and the inference host
	var servingBlock map[string]any
	var inference any
	if isNull {
		servingBlock = map[string]any{}
		for _, k := range servingKeys() {
			servingBlock[k] = nil
		}
		servingBlock["kind"] = nil
		miss.Add("serving", "null agent: no model is served")
		inference = R.null("hosts.inference", "null agent: no inference host")
	} else {
		var f serving.Facts
		if err := readJSON(filepath.Join(dir, "artifacts/serving/facts-prepare.json"), &f); err != nil {
			fr, _, err := serving.RemoteFacts(2 * time.Minute)
			if err != nil {
				return nil, fmt.Errorf("serving facts: %w", err)
			}
			f = fr
		}
		UseRelay(st.Relay)
		var err error
		servingBlock, err = recordServing(dir, f, st.ModelsEndIssue, miss)
		if err != nil {
			return nil, err
		}
		if st.Relay != nil {
			servingBlock["relay"] = map[string]any{"route": st.Relay.Route(), "auth": "none", "hops": int64(2)}
		}
		inference = serving.Hardware(f, servingBlock["gpus"], miss)
		for k, v := range servingBlock {
			if v == nil && !covered("serving."+k, miss) {
				miss.Add("serving."+k, "not found in the engine's argv, config line or files")
			}
		}
	}
	hosts := map[string]any{"build": buildHost(miss), "inference": inference}

	// environment
	lock := st.EnvironmentLock
	jd := j.Describe()
	mounts := jd["mounts"]
	delete(jd, "mounts")
	if ml, ok := mounts.([]any); ok {
		for i, x := range ml {
			if m, ok := x.(map[string]any); ok && m["source"] == nil {
				miss.Add(fmt.Sprintf("environment.mounts[%d].source", i), fmt.Sprintf("a %v mount has no host source", m["kind"]))
			}
		}
	}
	nnp := any(nil)
	if st.SandboxCheck != nil {
		for _, c := range st.SandboxCheck.Checks {
			if c.Name == "no-new-privs" {
				nnp = c.OK
			}
		}
	}
	if nnp == nil {
		miss.Add("environment.jail.no_new_privs", "the sandbox check did not run")
	}
	jd["no_new_privs"] = nnp
	jd["new_session_tested"] = NewSessionTested
	jd["root"] = "tmpfs, remounted read-only (bwrap --remount-ro /)"
	np, nv := lockTool(lock, "node")
	if np != "" {
		np = filepath.Join(np, "bin/node")
	}
	cp, cv := lockTool(lock, "chromium")
	if cp != "" {
		cp = filepath.Join(cp, "chrome-linux64/chrome")
	}
	pp, pv := lockTool(lock, "python3")
	gp, gv := lockTool(lock, "git")
	toolchain := map[string]any{
		"node":     toolEntry(np, nv, "no Node in the environment lock", "environment.toolchain.node", miss),
		"chromium": toolEntry(cp, cv, "no Chromium pinned in the environment lock", "environment.toolchain.chromium", miss),
		"python3":  toolEntry(pp, pv, "no Python 3 in the environment lock", "environment.toolchain.python3", miss),
		"git":      toolEntry(gp, gv, "no git in the environment lock", "environment.toolchain.git", miss),
		"lmark":    toolEntry(st.Toolchain.Lmark, short(st.RunnerCommit), "", "environment.toolchain.lmark", miss),
	}
	if isNull {
		toolchain["omp"] = R.null("environment.toolchain.omp", "null agent: omp is not mounted")
	} else {
		toolchain["omp"] = toolEntry(st.Toolchain.Omp, ompVersion(st.Toolchain.Omp), "", "environment.toolchain.omp", miss)
	}
	tdig := map[string]any{}
	for k, v := range toolchain {
		if m, ok := v.(map[string]any); ok {
			tdig[k] = map[string]any{"version": m["version"], "sha256": m["sha256"]}
		} else {
			tdig[k] = nil
		}
	}
	toolDigest, _ := jcs.SHA256Key(tdig)
	var sc any
	if st.SandboxCheck != nil {
		checks := []any{}
		for _, c := range st.SandboxCheck.Checks {
			checks = append(checks, map[string]any{"name": c.Name, "ok": c.OK, "detail": c.Detail})
		}
		abs := []any{}
		for _, a := range st.SandboxCheck.AbstractSockets {
			abs = append(abs, a)
		}
		sc = map[string]any{"passed": st.SandboxCheck.Passed, "ran_at": st.SandboxCheck.RanAt, "checks": checks,
			"abstract_sockets": abs}
	} else {
		sc = R.null("environment.sandbox_check", "the sandbox check did not run")
	}
	environment := map[string]any{
		"isolation": "bubblewrap", "official": false, "label": validate.JailLabel,
		"bubblewrap_version": orNil(jail.BwrapVersion()),
		"image_digest":       R.null("environment.image_digest", "no container image: the first-light jail binds host files read-only"),
		"toolchain":          toolchain, "toolchain_digest": toolDigest,
		"limits": map[string]any{"cpu": nil, "memory": nil, "disk": nil, "processes": nil},
		"network": map[string]any{"mode": "host network namespace shared (first light, decision 2)",
			"egress": []any{map[string]any{"name": "all", "connect": "any (not filtered)", "listen": "any (not filtered)"}}},
		"jail": jd, "mounts": mounts, "sandbox_check": sc,
	}
	if st.SupplyChain {
		environment["network"] = map[string]any{"mode": sandbox.AgentNetworkPolicy,
			"egress": []any{
				map[string]any{"name": "model", "listen": st.Relay.URL(), "connect": "run-owned model relay"},
				map[string]any{"name": "registry", "listen": fmt.Sprintf("http://127.0.0.1:%d", j.RegistryPort), "connect": "pinned npm registry proxy"},
			}}
	}
	miss.Add("environment.limits", "the first-light jail sets no cpu, memory, disk or process limits")

	// prompt
	prompt := map[string]any{"source_path": "tasks/" + st.Task + "/PROMPT.md", "source_sha256": manifest["prompt_sha256"],
		"source_bytes": manifest["prompt_bytes"], "delivered_sha256": orNil(st.DeliveredSHA256),
		"delivered_bytes": nil, "delivery": orNil(st.Delivery), "match": nil}
	if st.DeliveredBytes != nil {
		prompt["delivered_bytes"] = *st.DeliveredBytes
	}
	if st.PromptMatch != nil {
		prompt["match"] = *st.PromptMatch
	} else {
		miss.Add("prompt", "no user message reached the session")
	}

	// times
	wd := map[string]any{"stall_window_s": st.StallWindowS, "fired": false, "fired_at": nil, "last_progress_at": nil,
		"last_progress_source": nil, "longest_gap_s": nil, "progress_sources": []any{}}
	if w := st.Watchdog; w != nil {
		srcs := []any{}
		for _, s := range w.ProgressSources {
			srcs = append(srcs, s)
		}
		wd = map[string]any{"stall_window_s": w.StallWindowS, "fired": w.Fired, "fired_at": w.FiredAt.V(),
			"last_progress_at": w.LastProgressAt.V(), "last_progress_source": orNil(w.LastProgressSource),
			"longest_gap_s": w.LongestGapS, "progress_sources": srcs}
	}
	if wd["fired_at"] == nil {
		miss.Add("times.watchdog.fired_at", "the watchdog did not fire")
	}
	times := map[string]any{"t_prepare_start": st.TPrepareStart.V(), "t_warmup_start": st.TWarmupStart.V(),
		"t_warmup_end": st.TWarmupEnd.V(), "t_delivery_runner": st.TDeliveryRunner.V(), "delivery_to_t0_s": nil,
		"clock_skew_s": 0.0, "clock_source": "build host CLOCK_REALTIME; omp writes session timestamps in the jail on the same kernel clock",
		"t0": st.T0.V(), "t_end": st.TEnd.V(), "t_end_seen": st.TEndSeen.V(), "wall_s": nil,
		"end_state": orNil(st.EndState), "end_reason": orNil(st.EndReason), "charged_to": orNil(st.ChargedTo),
		"watchdog": wd}
	if isNull {
		miss.Add("times.t_warmup_start", "null agent: no warm-up")
		miss.Add("times.t_warmup_end", "null agent: no warm-up")
	}
	if !t0.IsZero() {
		times["delivery_to_t0_s"] = round3(t0.Sub(st.TDeliveryRunner.Time).Seconds())
		if !tEnd.IsZero() {
			times["wall_s"] = round3(tEnd.Sub(t0).Seconds())
		}
	} else {
		miss.Add("times.t0", "no user message reached the session")
		miss.Add("times.delivery_to_t0_s", "no t0")
		miss.Add("times.wall_s", "no t0")
	}
	if st.EndReason == "" {
		miss.Add("times.end_reason", "a clean end needs no reason")
	}

	// usage
	summ := session.Summarize(files, time.Time{}, time.Time{})
	reqs := session.Requests(files)
	wfiles := session.Find(filepath.Join(dir, "artifacts/warmup-sessions"))
	wreqs := session.Requests(wfiles)
	tokOrNull := func(field string, p *int64) any {
		if p == nil {
			if summ.Requests == 0 {
				return R.null(field, "no model request in the run")
			}
			return R.null(field, "not reported in session.jsonl usage")
		}
		return *p
	}
	usage := map[string]any{"input": tokOrNull("usage.input", summ.Tokens.Input),
		"output": tokOrNull("usage.output", summ.Tokens.Output), "cache_read": tokOrNull("usage.cache_read", summ.Tokens.CacheRead),
		"cache_write": tokOrNull("usage.cache_write", summ.Tokens.CacheWrite), "reasoning": nil,
		"requests": summ.Requests, "turns": summ.Turns, "tool_calls": summ.ToolCalls, "compactions": summ.Compactions,
		"subagents": summ.Subagents, "cost_usd": nil, "cost_source": nil, "warmup_requests_in_run": countBefore(reqs, t0)}
	if summ.Tokens.Reasoning != nil {
		usage["reasoning"] = *summ.Tokens.Reasoning
	} else if summ.Requests > 0 {
		miss.Add("usage.reasoning", "omp 19.2.1 writes reasoningTokens only when non-zero and wrote none")
	} else {
		miss.Add("usage.reasoning", "no model request in the run")
	}
	if summ.CostSeen && !isNull {
		usage["cost_usd"] = summ.CostTotal
		usage["cost_source"] = "local"
	} else {
		miss.Add("usage.cost_usd", "no cost reported")
		miss.Add("usage.cost_source", "no cost reported")
	}
	pm, ax := []any{}, []any{}
	for _, m := range summ.PerModel {
		pm = append(pm, usageEntry(m, false))
	}
	for _, m := range summ.Auxiliary {
		ax = append(ax, usageEntry(m, true))
	}
	usage["per_model"], usage["auxiliary"] = pm, ax
	purposes := []any{}
	seenP := map[string]bool{}
	var wsum session.Tokens
	for _, q := range wreqs {
		if !seenP[q.Purpose] {
			seenP[q.Purpose] = true
			purposes = append(purposes, q.Purpose)
		}
		addTok(&wsum.Input, q.Tokens.Input)
		addTok(&wsum.Output, q.Tokens.Output)
		addTok(&wsum.CacheRead, q.Tokens.CacheRead)
		addTok(&wsum.CacheWrite, q.Tokens.CacheWrite)
		addTok(&wsum.Reasoning, q.Tokens.Reasoning)
	}
	if isNull {
		usage["prepare_usage"] = R.null("usage.prepare_usage", "null agent: no warm-up")
	} else {
		pu := map[string]any{"requests": int64(len(wreqs)), "purposes": purposes}
		for k, p := range map[string]*int64{"input": wsum.Input, "output": wsum.Output, "cache_read": wsum.CacheRead,
			"cache_write": wsum.CacheWrite, "reasoning": wsum.Reasoning} {
			if p == nil {
				pu[k] = R.null("usage.prepare_usage."+k, "the warm-up made no model request with this count")
			} else {
				pu[k] = *p
			}
		}
		usage["prepare_usage"] = pu
	}
	var servedBy any
	if ledger != nil {
		servedBy = ledger.Served
		if !ledger.Summary.Coverage.Attribution || !ledger.Summary.Coverage.Traffic {
			miss.Add("served_by", "record/1 relay coverage incomplete; known answering-model counts are partial")
		}
	} else {
		sessionCounts := []any{}
		for _, m := range sortedKeys(summ.Models) {
			sessionCounts = append(sessionCounts, map[string]any{"model": m, "requests": summ.Models[m],
				"source": "model field of the assistant messages in session.jsonl"})
		}
		servedBy = sessionCounts
	}

	// telemetry
	var tblock map[string]any
	var tmiss []any
	if isNull {
		tblock, tmiss = NullTelemetry("null agent: no model or engine in the run")
	} else {
		var paths []string
		for _, p := range files.All() {
			paths = append(paths, p)
		}
		b, m, err := r.tel(dir, st).Summarize(dir, t0, tEnd, paths)
		if err != nil {
			tblock, tmiss = NullTelemetry("telemetry summarize failed: " + err.Error())
		} else {
			if json.Unmarshal(b, &tblock) != nil || tblock == nil {
				tblock, tmiss = NullTelemetry("telemetry returned no block")
			} else if len(m) > 0 {
				_ = json.Unmarshal(m, &tmiss)
			}
		}
	}
	if len(st.GuardBusy) > 0 && tblock != nil {
		// a guard terminal worked during the run: not exclusive, whatever the engine counts said (lead, 2026-11-28)
		tblock["exclusive"] = false
		src, _ := tblock["sources"].(map[string]any)
		if src == nil {
			src = map[string]any{}
		}
		src["exclusive"] = "runner guard: " + strings.Join(st.GuardBusy, ", ") +
			" working during the run, so the run is not exclusive"
		tblock["sources"] = src
		var keep []any
		for _, x := range tmiss {
			if e, ok := x.(map[string]any); ok && (e["field"] == "telemetry.exclusive" || e["field"] == "telemetry.sources") {
				continue
			}
			keep = append(keep, x)
		}
		tmiss = keep
	}
	crashes, crashMissing, err := collectCrashes(dir, isNull)
	if err != nil {
		return nil, err
	}
	tblock["crashes"] = nil
	if crashes == nil {
		miss.Add("telemetry.crashes", crashMissing)
	} else {
		tblock["crashes"] = *crashes
		src, _ := tblock["sources"].(map[string]any)
		if src == nil {
			src = map[string]any{}
			tblock["sources"] = src
			tmiss = slices.DeleteFunc(tmiss, func(x any) bool {
				e, ok := x.(map[string]any)
				return ok && e["field"] == "telemetry.sources"
			})
		}
		src["crashes"] = telemetry.ArtifactCrashEvidence
	}
	for _, x := range tmiss {
		if e, ok := x.(map[string]any); ok {
			f, _ := e["field"].(string)
			why, _ := e["reason"].(string)
			if f != "" {
				miss.Add(f, why)
			}
		}
	}

	record := map[string]any{"versions": versions, "run": run, "harness": harness, "serving": servingBlock,
		"hosts": hosts, "environment": environment, "prompt": prompt, "times": times, "usage": usage,
		"served_by": servedBy, "telemetry": tblock, "preview": nil, "gate": nil, "manifest_sha256": ""}
	miss.Add("preview", "no owner preview has run")
	if st.AppGate {
		var verdict gate.Verdict
		if err := readJSON(filepath.Join(dir, gate.Evidence, "verdict.json"), &verdict); err != nil {
			return nil, fmt.Errorf("required app gate verdict: %w", err)
		}
		record["gate"] = verdict
	} else {
		miss.Add("gate", "no owner preview gate has run")
	}

	// every remaining null gets the generic reason, so the null rule holds and the gap is visible
	norm, err := jcs.Normalize(record)
	if err != nil {
		return nil, err
	}
	fields := map[string]bool{}
	for _, e := range miss.Entries {
		fields[validate.NormalizePath(e["field"].(string))] = true
	}
	for _, p := range validate.NullPaths(norm) {
		if !validate.Covered(p, fields) {
			miss.Add(p, GenericMissing)
			fields[p] = true
		}
	}
	// drop duplicate entries, keep the first reason
	seen := map[string]bool{}
	list := []any{}
	for _, e := range miss.Entries {
		f := validate.NormalizePath(e["field"].(string))
		if seen[f] {
			continue
		}
		seen[f] = true
		list = append(list, map[string]any{"field": f, "reason": e["reason"]})
	}
	record["missing"] = list
	_ = writeJSON(filepath.Join(dir, "artifacts/runner/errors.json"), st.Errors)
	return record, nil
}

func addTok(dst **int64, v *int64) {
	if v == nil {
		return
	}
	if *dst == nil {
		var z int64
		*dst = &z
	}
	**dst += *v
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func covered(field string, miss *serving.Missing) bool {
	fields := map[string]bool{}
	for _, e := range miss.Entries {
		fields[validate.NormalizePath(e["field"].(string))] = true
	}
	return validate.Covered(field, fields)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func servingKeys() []string {
	s := schema.Build()
	props := s["properties"].(schema.M)["serving"].(schema.M)["properties"].(schema.M)
	return sortedKeys(props)
}

// visionInput reads the model's input list from models.yml (a line `input: [text]` or `input: [text, image]`).
func visionInput(path string) any {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	for _, l := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(t, "input:"); ok {
			return strings.Contains(v, "image")
		}
	}
	return nil
}
