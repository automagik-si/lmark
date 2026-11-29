// Command lmark-relay is the TCP relay between omp on the build host and the inference engine in the
// gpu-workbench container, with telemetry for lmark (RFC-0006). It is the Go port of
// ops-notes/gpu-workbench/inkling-relay.py.
//
// It listens on 127.0.0.1:<listen_port> and, for each accepted connection, starts
//
//	incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- python3 -u -c <PUMP>
//
// and pumps bytes both ways through the pump's stdin and stdout; PUMP connects to 127.0.0.1:<target_port> inside
// the container. Every chunk is written on as it arrives. The response side ending ends the connection; the
// client closing its side closes the pump's stdin while the response keeps flowing.
//
// Telemetry, none of it able to stop a byte: a JSONL log (relay start and stop, connection open and close, one
// record per HTTP request with its timing, status, response id and usage numbers, and a drop or abort for every
// connection that closed with a response in flight) and a 128-byte stats file (internal/telemetry). Bodies are
// never logged; only the first 1 KiB and the last 4 KiB of each response body are scanned.
//
// Usage:
//
//	lmark-relay [listen_port] [target_port] [--log PATH] [--stats PATH] [--upstream-tcp HOST:PORT]
//	            [--incus-target REMOTE:INSTANCE] [--incus-project PROJECT]
//
//	listen_port      default 18000 (always on 127.0.0.1; 0 picks a free port)
//	target_port      default 8000, the engine port inside the container
//	--log            or LMARK_RELAY_LOG; default $XDG_STATE_HOME/inkling-relay/relay.jsonl; "-" disables
//	--stats          or LMARK_RELAY_STATS; default relay.stats next to the log; "-" disables
//	--upstream-tcp   or LMARK_RELAY_UPSTREAM_TCP; connect straight to HOST:PORT instead of incus exec (tests)
//	--incus-target   default gpu-host-os:gpu-workbench
//	--incus-project  default arcak-svc
//
// SIGTERM or SIGINT: log relay_stopping, stop accepting, close every open connection (a response in flight is a
// relay-side drop), give them up to 3 s to log their close, log relay_stop, exit 0.
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const usageText = `usage: lmark-relay [listen_port] [target_port] [--log PATH] [--stats PATH] [--upstream-tcp HOST:PORT]
                   [--incus-target REMOTE:INSTANCE] [--incus-project PROJECT]
  listen_port      default 18000, on 127.0.0.1 (0 picks a free port)
  target_port      default 8000, the engine port inside the container
  --log PATH       or LMARK_RELAY_LOG; default $XDG_STATE_HOME/inkling-relay/relay.jsonl; "-" disables
  --record-root DIR --record-run RUN  capture entities in a private run store
  --stats PATH     or LMARK_RELAY_STATS; default relay.stats next to the log; "-" disables
  --upstream-tcp   or LMARK_RELAY_UPSTREAM_TCP; connect to HOST:PORT instead of incus exec
  --audit-models   include a bounded answering-model identifier in per-run events
  --null-agent     serve a local models health response with no upstream
  --incus-target   default gpu-host-os:gpu-workbench
  --incus-project  default arcak-svc
`

type config struct {
	listenPort            int
	targetPort            int
	logPath               string // "" = disabled
	statsPath             string // "" = disabled
	upstreamTCP           string // "" = incus exec
	auditModels           bool
	recordRoot, recordRun string
	nullAgent             bool // local sandbox health response, no upstream
	incusTarget           string
	incusProject          string

	// tests only
	pumpArgv []string          // replaces the incus exec command line
	observe  func(line []byte) // sees every log line after it was written
}

var errHelp = errors.New("help")

func parseArgs(args []string, getenv func(string) string) (config, error) {
	cfg := config{listenPort: 18000, targetPort: 8000, incusTarget: "gpu-host-os:gpu-workbench",
		incusProject: "arcak-svc"}
	opts := map[string]string{}
	valued := map[string]bool{"log": true, "stats": true, "upstream-tcp": true, "incus-target": true,
		"incus-project": true, "record-root": true, "record-run": true}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-h" || a == "--help" {
			return cfg, errHelp
		}
		if a == "--audit-models" {
			cfg.auditModels = true
			continue
		}
		if a == "--null-agent" {
			cfg.nullAgent = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			name, val, hasVal := strings.Cut(a[2:], "=")
			if !valued[name] {
				return cfg, fmt.Errorf("unknown option %s", a)
			}
			if !hasVal {
				if i+1 >= len(args) {
					return cfg, fmt.Errorf("%s needs a value", a)
				}
				i++
				val = args[i]
			}
			opts[name] = val
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) > 2 {
		return cfg, fmt.Errorf("too many arguments: %s", strings.Join(pos[2:], " "))
	}
	ports := []*int{&cfg.listenPort, &cfg.targetPort}
	for i, p := range pos {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 65535 {
			return cfg, fmt.Errorf("bad port %q", p)
		}
		*ports[i] = n
	}
	pick := func(opt, env string) string {
		if v := opts[opt]; v != "" {
			return v
		}
		if env != "" {
			return getenv(env)
		}
		return ""
	}
	stateDir := filepath.Join(stateHome(getenv), "inkling-relay")
	logPath := pick("log", "LMARK_RELAY_LOG")
	if logPath == "" {
		logPath = filepath.Join(stateDir, "relay.jsonl")
	}
	statsPath := pick("stats", "LMARK_RELAY_STATS")
	if statsPath == "" {
		if logPath != "-" {
			statsPath = filepath.Join(filepath.Dir(logPath), "relay.stats")
		} else {
			statsPath = filepath.Join(stateDir, "relay.stats")
		}
	}
	if logPath != "-" {
		cfg.logPath = logPath
	}
	if statsPath != "-" {
		cfg.statsPath = statsPath
	}
	if up := pick("upstream-tcp", "LMARK_RELAY_UPSTREAM_TCP"); up != "" && !cfg.nullAgent {
		host, port, err := net.SplitHostPort(up)
		if err != nil {
			return cfg, fmt.Errorf("bad --upstream-tcp %q: %v", up, err)
		}
		if n, err := strconv.Atoi(port); err != nil || n <= 0 || n > 65535 {
			return cfg, fmt.Errorf("bad --upstream-tcp port %q", port)
		}
		if host == "" {
			host = "127.0.0.1"
		}
		cfg.upstreamTCP = net.JoinHostPort(host, port)
	}
	if v := opts["incus-target"]; v != "" {
		cfg.incusTarget = v
	}
	if v := opts["incus-project"]; v != "" {
		cfg.incusProject = v
	}
	cfg.recordRoot, cfg.recordRun = opts["record-root"], opts["record-run"]
	if (cfg.recordRoot == "") != (cfg.recordRun == "") {
		return cfg, errors.New("--record-root and --record-run must be used together")
	}
	return cfg, nil
}

// stateHome is $XDG_STATE_HOME when it is an absolute path, else ~/.local/state.
func stateHome(getenv func(string) string) string {
	if s := getenv("XDG_STATE_HOME"); filepath.IsAbs(s) {
		return s
	}
	home := getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".local", "state")
}

func orOff(path string) string {
	if path == "" {
		return "off"
	}
	return path
}

// run is main without the exit: the relay's whole life, returning the exit code.
func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	cfg, err := parseArgs(args, getenv)
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, usageText)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "lmark-relay: %v\n%s", err, usageText)
		return 2
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigs)
	r, err := newRelay(cfg, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "lmark-relay: %v\n", err)
		return 1
	}
	target := cfg.upstreamTCP
	if cfg.nullAgent {
		target = r.target
	} else if target == "" {
		target = fmt.Sprintf("%s (project %s) 127.0.0.1:%d", cfg.incusTarget, cfg.incusProject, cfg.targetPort)
	}
	fmt.Fprintf(stdout, "relay 127.0.0.1:%d -> %s, log %s, stats %s\n", r.port, target, orOff(cfg.logPath),
		orOff(cfg.statsPath))
	go func() {
		select {
		case <-sigs:
			r.Stop()
		case <-r.stopCh:
		}
	}()
	r.Run()
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
