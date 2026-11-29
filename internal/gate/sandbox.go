package gate

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/sandbox"
)

type process struct {
	policy  *audit.Policy
	cmd     *exec.Cmd
	info    *os.File
	unblock *os.File
	pid     *os.Process
	network sandbox.Network
	done    chan struct{}
	err     error
	trace   string
}

func startProcess(j jail.Jail, trace, phase string, output io.Writer, argv, setup []string, policy *audit.Policy, extra ...*os.File) (*process, error) {
	if !j.PrivateNetwork || runtime.GOARCH != "amd64" {
		return nil, errors.New("the socket monitor requires a private bubblewrap namespace on Linux amd64")
	}
	if err := os.MkdirAll(trace, 0o700); err != nil {
		return nil, err
	}
	info, ready, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer ready.Close()
	filter, load, err := os.Pipe()
	if err != nil {
		info.Close()
		return nil, err
	}
	defer filter.Close()
	if err := errors.Join(audit.SocketFilter(load, strings.HasSuffix(phase, ".browser")), load.Close()); err != nil {
		info.Close()
		return nil, err
	}
	block, unblock, err := os.Pipe()
	if err != nil {
		info.Close()
		return nil, err
	}
	defer block.Close()
	// Hold the sandbox before it can exec contestant or browser code.
	// An existing browser descriptor keeps its original position.
	setup = append(setup, "--unshare-user", "--disable-userns", "--info-fd", "3", "--seccomp", "4",
		"--block-fd", strconv.Itoa(5+len(extra)))
	args := []string{"--kill-on-exit", "-f", "-ff", "-s", "0", "-v", "-yy", "-o", filepath.Join(trace, phase),
		"-e", "trace=execve,%network,io_uring_setup"}
	jailArgv := j.Argv(argv, setup...)
	if phase == "install" {
		args = audit.WrapInstaller(filepath.Join(trace, phase), jailArgv)[1:]
	} else if policy != nil && !policy.Network.Browser {
		args = audit.Wrap(filepath.Join(trace, phase), jailArgv)[1:]
	} else {
		args = append(args, jailArgv...)
	}
	cmd := exec.Command("strace", args...)
	cmd.ExtraFiles = append(append([]*os.File{ready, filter}, extra...), block)
	cmd.Stdout, cmd.Stderr = output, output
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		info.Close()
		unblock.Close()
		return nil, err
	}
	p := &process{cmd: cmd, info: info, unblock: unblock, done: make(chan struct{}), trace: filepath.Join(trace, phase), policy: policy}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	return p, nil
}

func (p *process) ready(ctx context.Context) error {
	defer p.info.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		return errors.New("missing sandbox startup deadline")
	}
	if err := p.info.SetReadDeadline(deadline); err != nil {
		return err
	}
	var info struct {
		Child int `json:"child-pid"`
	}
	if err := json.NewDecoder(p.info).Decode(&info); err != nil {
		return fmt.Errorf("bubblewrap did not confirm a private namespace: %w", err)
	}
	if info.Child <= 1 {
		return errors.New("bubblewrap omitted namespace PID")
	}
	var err error
	p.pid, err = os.FindProcess(info.Child)
	if err != nil {
		return err
	}
	p.network, err = sandbox.ObserveNetwork(info.Child)
	if err != nil {
		return err
	}
	if err := p.network.VerifyLoopback(); err != nil {
		return err
	}
	_, err = p.unblock.Write([]byte{1})
	if err != nil {
		return err
	}
	err = p.unblock.Close()
	p.unblock = nil
	return err
}

func (p *process) stop() {
	select {
	case <-p.done:
	default:
		if p.pid != nil {
			p.pid.Kill()
		} else {
			p.cmd.Process.Kill()
		}
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			p.cmd.Process.Kill()
			<-p.done
		}
	}
	if p.pid != nil {
		p.pid.Release()
	}
	if p.unblock != nil {
		p.unblock.Close()
	}
}

type socketPolicy struct {
	tcp     []int
	unix    []string
	browser bool
}

func (p socketPolicy) audit() audit.SocketPolicy {
	return audit.SocketPolicy{TCP: p.tcp, Unix: p.unix, Browser: p.browser}
}

type networkSummary struct {
	Allowed int `json:"allowed"`
	Denied  int `json:"denied"`
	Gap     int `json:"gaps"`
}

func inspectTrace(base, phase string, policy socketPolicy, out io.Writer) networkSummary {
	var sum networkSummary
	paths, err := filepath.Glob(base + ".*")
	if err != nil || len(paths) == 0 {
		sum.Gap++
		return sum
	}
	emit := func(call, class string, allowed bool) {
		disposition := "allowed"
		switch {
		case class == "unparsed":
			disposition = "unverified"
			sum.Gap++
		case allowed:
			sum.Allowed++
		default:
			disposition = "denied"
			sum.Denied++
		}
		if _, err := fmt.Fprintf(out, "%s process-tree %s %s %s\n", phase, call, class, disposition); err != nil {
			sum.Gap++
		}
	}
	for _, path := range paths {
		if err := scanTrace(path, policy, emit); err != nil {
			sum.Gap++
		}
	}
	return sum
}

func scanTrace(path string, policy socketPolicy, emit func(string, string, bool)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 2<<20)
	finished := false
	for scan.Scan() {
		line := audit.UntimedLine(scan.Text())
		if strings.HasPrefix(line, "+++ ") {
			finished = true
		}
		audit.InspectNetworkLine(line, policy.audit(), emit)
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if !finished {
		return errors.New("trace ended without a process exit")
	}
	return nil
}
