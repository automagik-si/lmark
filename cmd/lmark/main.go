// Command lmark is the lmark runner (RFC-0003): prepare, run, record, validate, go, sandbox-check, task-manifest,
// schema. The same static binary runs inside the jail as the sandbox check and as the null agent.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/nullagent"
	"automagik.si/lmark/internal/preview"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/sandbox"
	"automagik.si/lmark/internal/schema"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/telemetry"
	"automagik.si/lmark/internal/validate"
)

// newTel is the telemetry the runner calls (RFC-0006, internal/telemetry), one per run: it reads that run's own
// relay log and stats. Return runner.NoopTelemetry{} to turn it off.
func newTel(relayLog, relayStats string) runner.Telemetry {
	cfg := telemetry.DefaultConfig()
	cfg.RelayLog, cfg.RelayStats = relayLog, relayStats
	return telemetry.Bind[runner.TelemetryRun](telemetry.New(cfg))
}

const usage = `lmark: the lmark runner (lmark 0.1, first light)

  lmark go --task T --system S [prepare and run flags]   prepare, run and record one run
  lmark prepare --task T --system S [--record] [--stall-window S] [--new-session=false] [--rerun-of ID] [--label k=v]...
  lmark run <run-id> [--record] [--delivery initial-message|hc-send-notes-off]
  lmark record <run-id> [--redo]
  lmark verify [--verifier-root DIR] <run-id>           verify a frozen record/1 revision
  lmark preview [--addr IP] <run-id>                    start a private owner preview
  lmark preview --stop <run-id>                         stop its preview
  lmark gate [--hidden-fixtures DIR] [--output DIR] <run-id>
  lmark scrub <run-id|run-dir> --stage DIR              stage and scan a private publication candidate
  lmark blind --plan NAME                              stage checked private judge text (blind --help for handoff)
  lmark arena --help                                   run the private loopback arena rehearsal
  lmark judge --help                                   run and replay the private local judge panel
  lmark integrity <run-id>                              scan the sealed integrity evidence
  lmark probe [--verifier-root DIR] [--replay DIGEST] <run-id>
  lmark probe calibrate [control flags]
  lmark score [--verifier-root DIR] [--probe-report DIGEST] <run-id>
  lmark validate <run-id|run-dir>
  lmark experiment verdict <plan.json>                  evaluate a tuning experiment
  lmark series verdict <series.json>                    evaluate a stability series
  lmark sandbox-check <run-id>                           rerun the in-jail check of a prepared run
  lmark task-manifest --task T [--hidden DIR]            write tasks/T/task.json and environment.lock.json
  lmark schema                                           print the measurements/1 JSON Schema

Run store: LMARK_RUN_STORE (default ~/.local/share/lmark/runs).
`

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

// parse lets flags come before or after the positional arguments.
func parse(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			os.Exit(2)
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "lmark:", err)
	os.Exit(1)
}

type gateFlags struct {
	enable, skip bool
	hidden       string
}

func (g *gateFlags) bind(fs *flag.FlagSet) {
	fs.BoolVar(&g.enable, "app-gate", os.Getenv("LMARK_APP_GATE") == "1", "run the 0.2 app gate after t_end")
	fs.BoolVar(&g.skip, "skip-app-gate", false, "skip the 0.2 app gate for first light")
	fs.StringVar(&g.hidden, "hidden-fixtures", gate.HiddenPath(), "private fixture directory")
}

type prepFlags struct {
	gate                                                          gateFlags
	supplyChain                                                   bool
	task, system, rerunOf, delivery, guard                        string
	stall                                                         float64
	newSession, allowDrift, sigstop, relayDrop, integrity, record bool
	labels                                                        list
}

func (p *prepFlags) bind(fs *flag.FlagSet, withRun bool) {
	fs.StringVar(&p.task, "task", "", "task id (tasks/<id>)")
	fs.StringVar(&p.system, "system", "", "system id (systems/<id>.json)")
	fs.StringVar(&p.rerunOf, "rerun-of", "", "run id this run repeats")
	fs.Float64Var(&p.stall, "stall-window", runner.DefaultStallWindowS, "stall watchdog window in seconds")
	fs.BoolVar(&p.newSession, "new-session", true, "run the agent under bwrap --new-session")
	fs.BoolVar(&p.allowDrift, "allow-env-drift", false, "prepare although the live environment differs from the lock")
	fs.Var(&p.labels, "label", "run label key=value (repeatable)")
	fs.StringVar(&p.guard, "guard", "", "terminals that must not be working (default LMARK_GUARD_TERMINALS or "+runner.DefaultGuards+"; none for no guard)")
	recordFlag(fs, &p.record)
	fs.BoolVar(&p.supplyChain, "supply-chain", false, "use the private agent network and record RFC-0029 registry evidence")
	if withRun {
		integrityFlag(fs, &p.integrity)
		p.gate.bind(fs)
		fs.StringVar(&p.delivery, "delivery", "initial-message", "prompt delivery: initial-message (A) or hc-send-notes-off (B)")
		fs.BoolVar(&p.sigstop, "test-sigstop", false, "watchdog test: SIGSTOP the agent once the prompt arrived")
		fs.BoolVar(&p.relayDrop, "test-relay-drop", false, "infra test: SIGTERM the run's own relay once a request is in flight")
	}
}

func (p *prepFlags) options() runner.PrepareOptions {
	labels := map[string]string{}
	for _, l := range p.labels {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			die(fmt.Errorf("--label %q is not key=value", l))
		}
		labels[k] = v
	}
	if p.sigstop {
		labels["test"] = "sigstop"
	}
	if p.relayDrop {
		labels["test"] = "relay-drop"
	}
	if p.task == "" || p.system == "" {
		die(fmt.Errorf("--task and --system are required"))
	}
	return runner.PrepareOptions{SupplyChain: p.supplyChain, RecordCapture: p.record, IntegrityAudit: p.integrity, Task: p.task, System: p.system, StallWindowS: p.stall, RerunOf: p.rerunOf,
		NewSession: p.newSession, AllowEnvDrift: p.allowDrift, Labels: labels, Guards: runner.Guards(p.guard)}
}

func newRunner() *runner.Runner {
	r, err := runner.New(newTel)
	if err != nil {
		die(err)
	}
	return r
}

func runDirOf(arg string) string {
	if st, err := os.Stat(arg); err == nil && st.IsDir() {
		return arg
	}
	return runner.RunDir(arg)
}

func report(res validate.Result) {
	fmt.Print(res.String())
	if !res.OK() {
		for _, c := range res {
			for _, p := range c.Problems {
				fmt.Printf("  check %d: %s\n", c.N, p)
			}
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "probe", "score":
		if err := probeScoreCommand(cmd, args); err != nil {
			die(err)
		}

	case "experiment", "series":
		if err := verdictCommand(cmd, args); err != nil {
			die(err)
		}

	case "scrub":
		os.Exit(scrubCommand(args, os.Stdout, os.Stderr))
	case "blind":
		os.Exit(blindCommand(args, os.Stdout, os.Stderr))
	case "arena":
		if err := arenaCommand(args); err != nil {
			die(err)
		}
	case "judge":
		os.Exit(judgeCommand(args, os.Stdout, os.Stderr))
	case "integrity":
		integrityCommand(args)
	case "null-agent":
		os.Exit(nullagent.Main(args))

	case "sandbox-check":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		inside := fs.Bool("inside", false, "run the checks here (inside the jail)")
		out := fs.String("out", "", "write the result here")
		home := fs.String("host-home", "", "the owner's home on the host")
		var paths, gids, writable, ro list
		fs.Var(&paths, "host-path", "host path that must be absent (repeatable)")
		fs.Var(&gids, "deny-gid", "group id the jail must not hold (repeatable)")
		fs.Var(&writable, "writable", "directory that must accept writes (repeatable)")
		fs.Var(&ro, "readonly", "directory that must refuse writes (repeatable)")
		env := fs.String("expect-env", "", "comma list of the environment variable names the jail sets")
		relay := fs.String("relay", "", "the run relay's models URL (required)")
		registry := fs.String("registry", "https://registry.npmjs.org/-/ping", "npm registry ping URL")
		private := fs.Bool("private-network", false, "check isolated loopback and unreachable external addresses")
		pos := parse(fs, args)
		if *inside {
			o := sandbox.Options{Out: *out, HostHome: *home, HostPaths: paths, Relay: *relay, Registry: *registry,
				Writable: writable, ReadOnly: ro, PrivateNetwork: *private}
			for _, g := range gids {
				n, err := strconv.Atoi(g)
				if err != nil {
					die(err)
				}
				o.DenyGIDs = append(o.DenyGIDs, n)
			}
			if *env != "" {
				o.ExpectEnv = strings.Split(*env, ",")
			}
			os.Exit(sandbox.Main(o))
		}
		if len(pos) != 1 {
			die(fmt.Errorf("usage: lmark sandbox-check <run-id>"))
		}
		res, err := newRunner().SandboxRecheck(pos[0])
		if err != nil {
			die(err)
		}
		data, _ := json.MarshalIndent(res, "", " ")
		fmt.Println(string(data))
		if !res.Passed {
			os.Exit(1)
		}

	case "jail-exec": // hidden: lmark jail-exec <run-id> -- program...
		if len(args) < 3 || args[1] != "--" {
			die(fmt.Errorf("usage: lmark jail-exec <run-id> -- program [args]"))
		}
		screen, code, err := newRunner().JailExec(args[0], args[2:], 5*time.Minute)
		if err != nil {
			die(err)
		}
		fmt.Print(screen)
		fmt.Printf("[jail-exec exit code %d]\n", code)
		os.Exit(int(code))

	case "schema":
		os.Stdout.Write(schema.JSON())

	case "task-manifest":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		task := fs.String("task", "", "task id")
		hidden := fs.String("hidden", "", "hidden set directory (default: the main checkout's tasks/<id>/hidden)")
		parse(fs, args)
		if *task == "" {
			die(fmt.Errorf("--task is required"))
		}
		repo, err := runner.RepoRoot()
		if err != nil {
			die(err)
		}
		m, lock, err := taskmanifest.Write(repo, *task, jail.DefaultToolchain(), *hidden)
		if err != nil {
			die(err)
		}
		fmt.Printf("tasks/%s/task.json: task_version %v\n", *task, m["task_version"])
		fmt.Printf("tasks/%s/environment.lock.json: runtime_digest %v\n", *task, lock["runtime_digest"])
		if m["missing"] != nil {
			b, _ := json.Marshal(m["missing"])
			fmt.Printf("missing: %s\n", b)
		}

	case "validate":
		if len(args) != 1 {
			die(fmt.Errorf("usage: lmark validate <run-id|run-dir>"))
		}
		res := validate.Dir(runDirOf(args[0]))
		report(res)
		if !res.OK() {
			os.Exit(1)
		}

	case "gate":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		hidden := fs.String("hidden-fixtures", gate.HiddenPath(), "private fixture directory")
		output := fs.String("output", "", "private evidence directory for a derived verdict")
		pos := parse(fs, args)
		if len(pos) != 1 {
			die(fmt.Errorf("usage: lmark gate [--hidden-fixtures DIR] [--output DIR] <run-id>"))
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		verdict, evidence, err := newRunner().Gate(ctx, pos[0], *hidden, *output)
		if err != nil {
			die(err)
		}
		fmt.Fprintln(os.Stderr, "Gate evidence:", evidence)
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(verdict); err != nil {
			die(err)
		}
		if !verdict.Passed {
			os.Exit(1)
		}

	case "gate-worker":
		if err := gate.Worker(args); err != nil {
			die(err)
		}

	case "preview":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		addr := fs.String("addr", "", "private IP (default: Tailscale IPv4 or 127.0.0.1)")
		stop := fs.Bool("stop", false, "stop the preview")
		pos := parse(fs, args)
		if len(pos) != 1 || (*stop && *addr != "") {
			die(fmt.Errorf("usage: lmark preview [--addr IP | --stop] <run-id>"))
		}
		if *stop {
			if err := preview.Stop(pos[0]); err != nil {
				die(err)
			}
		} else if err := preview.Start(pos[0], *addr); err != nil {
			die(err)
		}

	case "preview-worker": // hidden: the Herdr-owned preview service
		if len(args) != 5 {
			die(fmt.Errorf("invalid preview worker arguments"))
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer cancel()
		if err := preview.Worker(ctx, args[0], args[1], args[2], args[3], args[4]); err != nil {
			die(err)
		}

	case "preview-serve": // hidden: starts the app and the loopback bridge inside bubblewrap
		if len(args) != 3 {
			die(fmt.Errorf("invalid jailed preview arguments"))
		}
		port, portErr := strconv.Atoi(args[0])
		setPort, boolErr := strconv.ParseBool(args[1])
		if portErr != nil || port < 1 || port > 65535 || boolErr != nil {
			die(fmt.Errorf("invalid jailed preview port"))
		}
		if err := preview.ServeJailed(port, setPort, args[2]); err != nil {
			die(err)
		}

	case "prepare":
		var p prepFlags
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		p.bind(fs, false)
		parse(fs, args)
		id, err := newRunner().Prepare(p.options())
		if err != nil {
			die(err)
		}
		fmt.Println(id)

	case "run":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		var g gateFlags
		g.bind(fs)
		var integrity, capture bool
		recordFlag(fs, &capture)
		integrityFlag(fs, &integrity)
		delivery := fs.String("delivery", "initial-message", "prompt delivery: initial-message (A) or hc-send-notes-off (B)")
		sigstop := fs.Bool("test-sigstop", false, "watchdog test: SIGSTOP the agent once the prompt arrived")
		relayDrop := fs.Bool("test-relay-drop", false, "infra test: SIGTERM the run's own relay once a request is in flight")
		guard := fs.String("guard", "", "terminals that must not be working (default: the prepare's guards)")
		pos := parse(fs, args)
		if len(pos) != 1 {
			die(fmt.Errorf("usage: lmark run <run-id>"))
		}
		var guards []string
		if *guard != "" {
			guards = runner.Guards(*guard)
		}
		if err := newRunner().Run(pos[0], runner.RunOptions{RecordCapture: capture, IntegrityAudit: integrity, Delivery: *delivery, TestSigstop: *sigstop,
			TestRelayDrop: *relayDrop, Guards: guards, AppGate: g.enable && !g.skip, HiddenFixtures: g.hidden}); err != nil {
			die(err)
		}

	case "verify":
		verifyRecord(args)

	case "record":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		redo := fs.Bool("redo", false, "record again a run whose record fails validation")
		pos := parse(fs, args)
		if len(pos) != 1 {
			die(fmt.Errorf("usage: lmark record <run-id> [--redo]"))
		}
		res, err := newRunner().Record(pos[0], *redo)
		if err != nil {
			die(err)
		}
		report(res)
		if !res.OK() {
			os.Exit(1)
		}

	case "go":
		var p prepFlags
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		p.bind(fs, true)
		parse(fs, args)
		r := newRunner()
		id, err := r.Prepare(p.options())
		if err != nil {
			if id != "" {
				fmt.Fprintln(os.Stderr, "lmark: run", id, "failed in prepare (no record)")
			}
			die(err)
		}
		if err := r.Run(id, runner.RunOptions{RecordCapture: p.record, IntegrityAudit: p.integrity, Delivery: p.delivery, TestSigstop: p.sigstop, TestRelayDrop: p.relayDrop,
			Guards: runner.Guards(p.guard), AppGate: p.gate.enable && !p.gate.skip, HiddenFixtures: p.gate.hidden}); err != nil {
			die(fmt.Errorf("run %s: %w", id, err))
		}
		res, err := r.Record(id, false)
		if err != nil {
			die(fmt.Errorf("record %s: %w", id, err))
		}
		report(res)
		fmt.Println("run", id, "->", filepath.Join(runner.Store(), id))
		if !res.OK() {
			os.Exit(1)
		}

	case "-h", "--help", "help":
		fmt.Print(usage)

	default:
		fmt.Fprintf(os.Stderr, "lmark: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
}
