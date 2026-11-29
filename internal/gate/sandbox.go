package gate

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/jail"
)

type process struct {
	cmd   *exec.Cmd
	info  *os.File
	pid   *os.Process
	done  chan struct{}
	err   error
	trace string
}

func startProcess(j jail.Jail, trace, phase string, output io.Writer, argv, setup []string, extra ...*os.File) (*process, error) {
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
	if err := errors.Join(socketFilter(load, strings.HasSuffix(phase, ".browser")), load.Close()); err != nil {
		info.Close()
		return nil, err
	}
	setup = append(setup, "--unshare-user", "--disable-userns", "--info-fd", "3", "--seccomp", "4")
	args := []string{"--kill-on-exit", "-f", "-ff", "-s", "0", "-v", "-yy", "-o", filepath.Join(trace, phase),
		"-e", "trace=execve,%network,io_uring_setup"}
	args = append(args, j.Argv(argv, setup...)...)
	cmd := exec.Command("strace", args...)
	cmd.ExtraFiles = append([]*os.File{ready, filter}, extra...)
	cmd.Stdout, cmd.Stderr = output, output
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		info.Close()
		return nil, err
	}
	p := &process{cmd: cmd, info: info, done: make(chan struct{}), trace: filepath.Join(trace, phase)}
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
}

// socketFilter prevents escapes through socket families that do not obey a network
// namespace, plus io_uring, whose network operations are invisible to syscall tracing.
func socketFilter(w io.Writer, browser bool) error {
	const (
		loadWord     = 0x20
		equals       = 0x15
		bitsSet      = 0x45
		ret          = 0x06
		archAMD64    = 0xc000003e
		allow        = 0x7fff0000
		deny         = 0x00050001
		ioUringSetup = 425
	)
	filter := []syscall.SockFilter{
		{Code: loadWord, K: 4}, // seccomp_data.arch
		{Code: equals, Jf: 11, K: archAMD64},
		{Code: loadWord, K: 0},                // seccomp_data.nr
		{Code: bitsSet, Jt: 9, K: 0x40000000}, // x32 ABI
		{Code: equals, Jt: 8, K: ioUringSetup},
		{Code: equals, Jt: 1, K: syscall.SYS_SOCKET},
		{Code: equals, Jf: 5, K: syscall.SYS_SOCKETPAIR},
		{Code: loadWord, K: 16}, // seccomp_data.args[0]
		{Code: equals, Jt: 3, K: syscall.AF_UNIX},
		{Code: equals, Jt: 2, K: syscall.AF_INET},
		{Code: equals, Jt: 1, K: syscall.AF_INET6},
		{Code: equals, Jf: 1, K: syscall.AF_NETLINK},
		{Code: ret, K: allow},
		{Code: ret, K: deny},
	}
	if browser {
		// Chromium probes IPv6 reachability with UDP even when the gate uses
		// an IPv4 literal. Keep IPv6 datagrams unavailable to the browser.
		const and = 0x54
		ipv6Datagrams := []syscall.SockFilter{
			{Code: loadWord, K: 0},
			{Code: equals, Jf: 6, K: syscall.SYS_SOCKET},
			{Code: loadWord, K: 16},
			{Code: equals, Jf: 4, K: syscall.AF_INET6},
			{Code: loadWord, K: 24},
			{Code: and, K: 0xf},
			{Code: equals, Jf: 1, K: syscall.SOCK_DGRAM},
			{Code: ret, K: 0x00050000 | uint32(syscall.EAFNOSUPPORT)},
		}
		filter = append(ipv6Datagrams, filter...)
	}
	return binary.Write(w, binary.LittleEndian, filter)
}

type socketPolicy struct {
	tcp     []int
	unix    []string
	browser bool
}

type networkSummary struct {
	Allowed int `json:"allowed"`
	Denied  int `json:"denied"`
	Gap     int `json:"gaps"`
}

var traceCall = regexp.MustCompile(`^([a-z0-9_]+)\(`)
var socketAddr = regexp.MustCompile(`sa_family=(AF_[A-Z0-9_]+)([^}]*)(?:}|$)`)
var inetPort = regexp.MustCompile(`sin6?_port=htons\(([0-9]+)\)`)
var unixPath = regexp.MustCompile(`sun_path="([^"]*)"`)

func (p socketPolicy) destination(family, details string) (string, bool) {
	switch family {
	case "AF_UNSPEC", "AF_NETLINK":
		return "kernel-local", true
	case "AF_UNIX":
		m := unixPath.FindStringSubmatch(details)
		if len(m) > 1 {
			for _, path := range p.unix {
				if m[1] == path {
					return "unix-bridge", true
				}
			}
		}
		return "unix", false
	case "AF_INET", "AF_INET6":
		m := inetPort.FindStringSubmatch(details)
		if len(m) < 2 {
			return "unparsed", false
		}
		local := strings.Contains(details, `"127.0.0.1"`) || strings.Contains(details, `"::1"`) ||
			strings.Contains(details, `"::ffff:127.0.0.1"`)
		if local {
			for _, port := range p.tcp {
				if m[1] == strconv.Itoa(port) {
					return "permitted-loopback", true
				}
			}
			return "other-loopback", false
		}
		return "non-loopback", false
	default:
		return "other-family", false
	}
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
		line := scan.Text()
		if strings.HasPrefix(line, "+++ ") {
			finished = true
		}
		call := traceCall.FindStringSubmatch(line)
		if len(call) == 0 {
			continue
		}
		switch call[1] {
		case "io_uring_setup":
			// libuv probes io_uring even for filesystem operations. A denied
			// setup creates no ring and cannot submit or hide a network attempt.
			if !strings.Contains(line, " = -1 EPERM") && !strings.Contains(line, " = -1 ENOSYS") {
				emit(call[1], "unparsed", false)
			}
		case "socket", "socketpair":
			allowed := false
			for _, family := range []string{"AF_UNIX", "AF_INET", "AF_INET6", "AF_NETLINK"} {
				if strings.HasPrefix(line, call[1]+"("+family+",") {
					allowed = true
					break
				}
			}
			if !allowed {
				emit(call[1], "other-family", false)
			}
		case "connect", "sendto", "sendmsg", "sendmmsg":
			destinations := socketAddr.FindAllStringSubmatch(line, -1)
			if len(destinations) == 0 && (strings.Contains(line, ", NULL,") || strings.Contains(line, "msg_name=NULL") ||
				strings.Contains(line, "ENOTSOCK")) {
				continue
			}
			if len(destinations) == 0 {
				emit(call[1], "unparsed", false)
			}
			for _, dest := range destinations {
				class, allowed := policy.destination(dest[1], dest[2])
				// The trusted browser's libc probes its own unavailable local name
				// service socket before consulting hosts. No service is mounted there.
				if policy.browser && dest[1] == "AF_UNIX" && strings.Contains(dest[2], `sun_path="/var/run/nscd/socket"`) &&
					strings.Contains(line, " = -1 ENOENT") {
					class, allowed = "browser-local-name-service", true
				}
				emit(call[1], class, allowed)
			}
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if !finished {
		return errors.New("trace ended without a process exit")
	}
	return nil
}
