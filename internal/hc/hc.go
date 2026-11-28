// Package hc wraps the herdr CLI calls the runner makes.
//
// Two agentbench bugs are designed out here: `--json` always comes before `--` and the program argv in `hc run`,
// and the status of `hc get --json` is read as {app, state} (endstate.TerminalState). `hc wait <t>` returns at once
// while a terminal is not working, so a bounded wait on an idle agent or a plain program uses WaitQuiet
// (`hc wait --output <text no program prints>`), which ends on exit, blocked, error or the timeout.
package hc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Bin is the hc binary.
var Bin = func() string {
	if b := os.Getenv("LMARK_HC"); b != "" {
		return b
	}
	if p, err := exec.LookPath("hc"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/bin/hc")
}()

// QuietSentinel is text no program prints; WaitQuiet waits for it.
const QuietSentinel = "lmark-wait-quiet-7f3a9c0e"

// Answer is a decoded JSON answer of hc.
type Answer map[string]any

// Str returns a string field.
func (a Answer) Str(k string) string { s, _ := a[k].(string); return s }

// Int returns an integer field.
func (a Answer) Int(k string) (int64, bool) {
	switch v := a[k].(type) {
	case float64:
		return int64(v), true
	case json.Number:
		i, err := v.Int64()
		return i, err == nil
	}
	return 0, false
}

// Live reports whether the terminal's program is still running.
func (a Answer) Live() bool { return a.Str("state") == "live" }

func run(timeout time.Duration, env []string, args ...string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, Bin, args...)
	// the hc client (a wait on a guard or on the agent) ends with lmark, however lmark ends; the runner locks the
	// calling goroutine to its thread, since the kernel sends the signal when the forking thread exits
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if env != nil {
		cmd.Env = env
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

func call(timeout time.Duration, env []string, args ...string) (Answer, error) {
	out, errb, err := run(timeout, env, args...)
	var a Answer
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	if jerr := dec.Decode(&a); jerr != nil {
		msg := strings.TrimSpace(string(errb))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		if err == nil {
			err = jerr
		}
		return Answer{}, fmt.Errorf("hc %s: %v: %s", args[0], err, msg)
	}
	return a, nil
}

// Version is `hc --version` ("hc 0.1.22" -> "0.1.22").
func Version() string {
	out, _, err := run(20*time.Second, nil, "--version")
	if err != nil {
		return ""
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

// RunBG starts a program as a herdr terminal:
// hc run --bg --no-parent --no-notify --name N --label L --cwd C --json -- argv...
func RunBG(name, label, cwd string, argv []string) (Answer, error) {
	args := []string{"run", "--bg", "--no-parent", "--no-notify", "--name", name, "--label", label}
	if cwd != "" {
		args = append(args, "--cwd", cwd)
	}
	args = append(args, "--json", "--")
	args = append(args, argv...)
	a, err := call(2*time.Minute, nil, args...)
	if err != nil {
		return a, err
	}
	if a.Str("address") == "" {
		return a, fmt.Errorf("hc run gave no address")
	}
	return a, nil
}

// Get is `hc get <t> --json`. The answer holds the whole argv (for a bwrap terminal about 17 KB): keep it out of
// logs.
func Get(t string) (Answer, error) { return call(time.Minute, nil, "get", t, "--json") }

// Wait is `hc wait <t> --timeout N --json`; it ends at the end of a turn, on blocked, error, exit or the timeout.
func Wait(t string, seconds int) (Answer, error) {
	if seconds < 1 {
		seconds = 1
	}
	return call(time.Duration(seconds+60)*time.Second, nil, "wait", t, "--timeout", strconv.Itoa(seconds), "--json")
}

// WaitQuiet is a bounded wait that an idle terminal does not end at once.
func WaitQuiet(t string, seconds int) (Answer, error) {
	if seconds < 1 {
		seconds = 1
	}
	return call(time.Duration(seconds+60)*time.Second, nil, "wait", t, "--output", QuietSentinel, "--timeout",
		strconv.Itoa(seconds), "--json")
}

// Read is the terminal's screen and history.
func Read(t string) string {
	out, _, _ := run(time.Minute, nil, "read", t)
	return string(out)
}

// Kill ends the terminal's program.
func Kill(t string) (Answer, error) { return call(time.Minute, nil, "kill", t, "--json") }

// Interrupt presses the stop key.
func Interrupt(t string) (Answer, error) { return call(time.Minute, nil, "interrupt", t, "--json") }

// Rm removes a finished terminal.
func Rm(t string) (Answer, error) { return call(time.Minute, nil, "rm", t, "--json") }

// Ls lists live terminals.
func Ls() ([]Answer, error) {
	a, err := call(time.Minute, nil, "ls", "--json")
	if err != nil {
		return nil, err
	}
	var out []Answer
	if l, ok := a["terminals"].([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				out = append(out, Answer(m))
			}
		}
	}
	return out, nil
}

// SendIfIdle is `hc send --if idle <t> <text>`. With stripTerminalEnv, the HC_* variables of the runner's own
// terminal are removed, so herdr has no sending terminal to name in a note.
func SendIfIdle(t, text string, stripTerminalEnv bool) (Answer, error) {
	var env []string
	if stripTerminalEnv {
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "HC_") {
				env = append(env, kv)
			}
		}
	}
	return call(2*time.Minute, env, "send", "--if", "idle", t, text, "--json")
}

// NotesSetting is "off" only when ~/.config/herdr-core/config.toml says notes = false; herdr has no per-terminal
// setting.
func NotesSetting() string {
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".config/herdr-core/config.toml"))
	if err != nil {
		return "on"
	}
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if strings.ReplaceAll(strings.TrimSpace(line), " ", "") == "notes=false" {
			return "off"
		}
	}
	return "on"
}

// KillAndWait kills a terminal and waits until its program has exited (bounded).
func KillAndWait(t string) Answer {
	_, _ = Kill(t)
	var g Answer
	for i := 0; i < 4; i++ {
		g, _ = Get(t)
		if !g.Live() {
			return g
		}
		_, _ = WaitQuiet(t, 10)
	}
	return g
}
