package audit

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const traceSet = "execve,execveat,open,openat,openat2,creat,clone,clone3,fork,vfork,%network,io_uring_setup"

func Wrap(base string, argv []string) []string {
	return wrap(base, argv, "0")
}

// WrapInstaller retains bounded exec arguments in the verifier's temporary
// trace. Only structured, redacted observations enter the sealed record.
func WrapInstaller(base string, argv []string) []string {
	return wrap(base, argv, "4096")
}

func wrap(base string, argv []string, stringLimit string) []string {
	return append([]string{"strace", "--kill-on-exit", "-ff", "-ttt", "-s", stringLimit, "-v", "-yy",
		"--decode-pids=pidns", "-A", "-o", base, "-e", "trace=" + traceSet, "--"}, argv...)
}

type Event struct {
	Type      string   `json:"type"`
	Policy    *Policy  `json:"policy,omitempty"`
	PolicySHA string   `json:"policy_sha256,omitempty"`
	PID       int      `json:"pid,omitempty"`
	Parent    int      `json:"parent_pid,omitempty"`
	Exec      []string `json:"exec_chain,omitempty"`
	Time      string   `json:"epoch,omitempty"`
	Operation string   `json:"operation,omitempty"`
	Class     string   `json:"class,omitempty"`
	Result    string   `json:"kernel_result,omitempty"`
	Decision  string   `json:"decision,omitempty"`
	ObjectSHA string   `json:"object_sha256,omitempty"`
	Dropped   *Drops   `json:"dropped,omitempty"`
}

type Drops struct {
	Tree    int `json:"tree"`
	File    int `json:"file"`
	Network int `json:"network"`
}

type atPath struct{ at, path string }
type processTrace struct {
	pid, parent int
	file        string
	spawn       string
	execs       []atPath
	exit        string
}

var (
	cString     = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	resumed     = regexp.MustCompile(`^<\.\.\. ([a-z0-9_]+) resumed> ?`)
	translation = regexp.MustCompile(`/\* ([0-9]+) in strace's PID NS \*/`)
	resultSplit = regexp.MustCompile(`\)\s+= `)
	returnPID   = regexp.MustCompile(`^[1-9][0-9]*`)
	descriptor  = regexp.MustCompile(`^[0-9]+<(.+)>$`)
	escape      = regexp.MustCompile(`\\(?:[0-7]{1,3}|.)`)
)

func timestamp(line string) (string, string) {
	at, rest, ok := strings.Cut(line, " ")
	if ok {
		if _, err := strconv.ParseFloat(at, 64); err == nil {
			return at, strings.TrimLeft(rest, " ")
		}
	}
	return "", line
}

func UntimedLine(line string) string {
	_, rest := timestamp(line)
	return rest
}

// Each per-task file may still contain a split syscall. Keep syscall entry time
// for ordering exec and clone across files.
func readTrace(path string, visit func(string, string)) (gaps int) {
	f, err := os.Open(path)
	if err != nil {
		return 1
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 2<<20)
	var prefix, begun string
	for scan.Scan() {
		at, line := timestamp(scan.Text())
		if at == "" {
			gaps++
			continue
		}
		if p, pending := strings.CutSuffix(line, "<unfinished ...>"); pending {
			if prefix != "" {
				gaps++
			}
			prefix, begun = strings.TrimRight(p, " "), at
			continue
		}
		if match := resumed.FindStringSubmatch(line); len(match) != 0 {
			if prefix == "" || !strings.HasPrefix(prefix, match[1]+"(") {
				gaps++
				continue
			}
			line, at = prefix+line[len(match[0]):], begun
			prefix = ""
		}
		if strings.HasPrefix(line, "+++ superseded") {
			// Linux exec from a nonleader changes a TID. Its history is ambiguous.
			gaps++
		}
		visit(at, line)
	}
	if scan.Err() != nil || prefix != "" {
		gaps++
	}
	return gaps
}

func parts(line string) (call, args, result string) {
	name, rest, ok := strings.Cut(line, "(")
	if !ok {
		return "", "", ""
	}
	split := resultSplit.FindAllStringIndex(rest, -1)
	if len(split) == 0 {
		return name, rest, ""
	}
	last := split[len(split)-1]
	return name, rest[:last[0]], rest[last[1]:]
}

func decodeEscapes(s string) string {
	return escape.ReplaceAllStringFunc(s, func(m string) string {
		switch m {
		case `\n`:
			return "\n"
		case `\r`:
			return "\r"
		case `\t`:
			return "\t"
		case `\f`:
			return "\f"
		case `\v`:
			return "\v"
		}
		if n, err := strconv.ParseUint(m[1:], 8, 8); err == nil {
			return string([]byte{byte(n)})
		}
		return m[1:]
	})
}

func quoted(args string) (path string, start, end int) {
	loc := cString.FindStringIndex(args)
	if loc == nil {
		return "", -1, -1
	}
	return decodeEscapes(args[loc[0]+1 : loc[1]-1]), loc[0], loc[1]
}

func childPID(result string) int {
	value := returnPID.FindString(result)
	if m := translation.FindStringSubmatch(result); len(m) != 0 {
		value = m[1]
	}
	pid, _ := strconv.Atoi(value)
	return pid
}

func discover(base string, policy Policy, drops *Drops) (map[int]*processTrace, int, string) {
	paths, err := filepath.Glob(base + ".*")
	if err != nil || len(paths) == 0 {
		drops.Tree++
	}
	tree := map[int]*processTrace{}
	member := func(pid int) *processTrace {
		if tree[pid] == nil {
			tree[pid] = &processTrace{pid: pid}
		}
		return tree[pid]
	}
	var entryPID int
	var entryTime string
	for _, path := range paths {
		pid, err := strconv.Atoi(strings.TrimPrefix(path, base+"."))
		if err != nil || pid <= 0 {
			drops.Tree++
			continue
		}
		p := member(pid)
		p.file = path
		drops.Tree += readTrace(path, func(at, line string) {
			if strings.HasPrefix(line, "+++ exited ") || strings.HasPrefix(line, "+++ killed ") {
				p.exit = at
			}
			name, args, result := parts(line)
			switch name {
			case "clone", "clone3", "fork", "vfork":
				if child := childPID(result); child != 0 {
					c := member(child)
					if c.parent != 0 {
						drops.Tree++
					}
					c.parent, c.spawn = pid, at
				}
			case "execve", "execveat":
				if result == "0" {
					path, _, _ := quoted(args)
					p.execs = append(p.execs, atPath{at, path})
					if path == policy.Entry && (entryTime == "" || at < entryTime) {
						entryPID, entryTime = pid, at
					}
				}
			}
		})
		if p.exit == "" {
			drops.Tree++
		}
	}
	for _, proc := range tree {
		if proc.file == "" {
			drops.Tree++
		}
	}
	if entryPID == 0 {
		drops.Tree++
	}
	return tree, entryPID, entryTime
}

func attribution(tree map[int]*processTrace, p *processTrace, entryPID int, entryTime, at string) ([]atPath, bool) {
	var ancestors []*processTrace
	for current := p; current != nil && len(ancestors) < len(tree); current = tree[current.parent] {
		ancestors = append(ancestors, current)
		if current.pid == entryPID {
			var chain []atPath
			slices.Reverse(ancestors)
			for i, member := range ancestors {
				cut := at
				if i+1 < len(ancestors) {
					cut = ancestors[i+1].spawn
				}
				if cut < entryTime {
					return nil, false
				}
				for _, exec := range member.execs {
					if exec.at >= entryTime && exec.at <= cut {
						chain = append(chain, exec)
					}
				}
			}
			return chain, len(chain) != 0
		}
	}
	return nil, false
}

// Collect seals a phase from the trace files. A failed launch still leaves a
// start/end pair with a coverage gap. The destination is new and append-only.
func Collect(base, destination string, policy Policy) (err error) {
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	var drops Drops
	tree, entryPID, entryTime := discover(base, policy, &drops)
	enc := json.NewEncoder(f)
	policySHA := policy.Digest()
	write := func(e Event) {
		if err == nil {
			e.PolicySHA = policySHA
			err = enc.Encode(e)
		}
	}
	write(Event{Type: "start", Policy: &policy, PID: entryPID, Time: entryTime})
	pids := make([]int, 0, len(tree))
	for pid := range tree {
		pids = append(pids, pid)
	}
	slices.Sort(pids)
	last := entryTime
	for _, pid := range pids {
		p := tree[pid]
		begin := p.spawn
		if pid == entryPID {
			begin = entryTime
		}
		if _, ok := attribution(tree, p, entryPID, entryTime, begin); !ok || entryPID == 0 {
			continue
		}
		parent := p.parent
		if pid == entryPID {
			parent = 0
		}
		write(Event{Type: "member", PID: pid, Parent: parent, Time: begin})
		last = max(last, p.exit)
		readTrace(p.file, func(at, line string) {
			chain, ok := attribution(tree, p, entryPID, entryTime, at)
			if !ok {
				return
			}
			event := Event{PID: pid, Parent: parent, Time: at}
			for _, exe := range chain {
				event.Exec = append(event.Exec, policy.executable(exe.path))
			}
			name, args, result := parts(line)
			event.Operation = name
			event.Result = outcome(result)
			switch name {
			case "open", "openat", "openat2", "creat", "execve", "execveat":
				if e, emit := fileEvent(event, args, result, policy); emit {
					if e.Decision == "unverified" {
						drops.File++
					}
					write(e)
				}
			default:
				InspectNetworkLine(line, policy.Network, func(_ string, class string, allowed bool) {
					e := event
					e.Type, e.Class, e.Decision = "network", class, "outside-policy"
					if allowed {
						e.Decision = "allowed"
					} else if class == "unparsed" {
						e.Decision = "unverified"
						drops.Network++
					}
					if name == "io_uring_setup" {
						drops.File++
					}
					write(e)
				})
			}
		})
		if p.exit != "" {
			write(Event{Type: "exit", PID: pid, Time: p.exit})
		}
	}
	write(Event{Type: "end", Time: last, Dropped: &drops})
	if err != nil {
		return fmt.Errorf("write audit spool: %w", err)
	}
	return f.Sync()
}

func outcome(result string) string {
	fields := strings.Fields(result)
	switch {
	case len(fields) == 0 || fields[0] == "?":
		return "unknown"
	case len(fields) >= 2 && fields[0] == "-1":
		return fields[1]
	default:
		return "ok"
	}
}

func fileEvent(e Event, args, returned string, p Policy) (Event, bool) {
	path, start, end := quoted(args)
	e.Type = "file"
	e.Decision, e.Class = "unverified", "unresolved-file"
	if start == -1 {
		// Invalid userspace pointers cannot identify a protected object.
		return e, e.Result != "EFAULT"
	}
	flags := args[end:]
	if e.Operation == "creat" || (strings.Contains(flags, "O_WRONLY") && !strings.Contains(flags, "O_RDWR")) ||
		strings.Contains(flags, "O_PATH") {
		return Event{}, false
	}
	if e.Result == "ok" && !strings.HasPrefix(e.Operation, "exec") {
		match := descriptor.FindStringSubmatch(returned)
		if len(match) == 0 {
			return e, true
		}
		resolved, _, _ := strings.Cut(match[1], "<")
		path = decodeEscapes(resolved)
	} else if !filepath.IsAbs(path) && start > 0 {
		dirfd := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(args[:start]), ","))
		if lo, hi := strings.Index(dirfd, "<"), strings.LastIndex(dirfd, ">"); lo >= 0 && hi > lo {
			base := decodeEscapes(dirfd[lo+1 : hi])
			if filepath.IsAbs(base) {
				// Leave dot-dot components intact until the mount identity is known.
				path = base + "/" + path
			}
		}
	}
	if e.Result != "ok" && strings.Contains("/"+path+"/", "/../") {
		// A failed read through an unresolved symlink cannot be corroborated.
		if p.protectedClass(filepath.Clean(path)) != "" {
			return e, true
		}
		return Event{}, false
	}
	if !filepath.IsAbs(path) {
		return e, e.Result == "ok"
	}
	path = filepath.Clean(path)
	e.ObjectSHA = digest([]byte(path))
	if class := p.mountClass(path); class != "" {
		e.Class, e.Decision = class, "allowed"
	} else if class := p.protectedClass(path); class != "" {
		e.Class, e.Decision = class, "outside-policy"
	} else if e.Result != "ok" || path == "/" {
		e.Class, e.Decision = "unclassified-lookup", "unclassified"
	}
	return e, true
}
