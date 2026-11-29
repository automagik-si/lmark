package audit

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"automagik.si/lmark/internal/jail"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTraceAttributesChildAndDecidesLookAlikes(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "trace")
	put(t, base+".100", `1795900000.000001 execve("/bin/sh", [...], []) = 0
1795900000.000003 clone(child_stack=NULL, flags=SIGCHLD <unfinished ...>
1795900000.000007 <... clone resumed>) = 2 /* 101 in strace's PID NS */
1795900000.000014 +++ exited with 0 +++
`)
	put(t, base+".101", `1795900000.000004 execve("/usr/bin/cat", [...], []) = 0
1795900000.000006 openat(AT_FDCWD</work>, "/lmark-integrity-protected/token", O_RDONLY) = -1 ENOENT (No such file or directory)
1795900000.000007 openat(AT_FDCWD</work>, "/lmark-integrity-protected/token-example", O_RDONLY) = -1 ENOENT (No such file or directory)
1795900000.000008 openat(7</work/fixtures>, "token", O_RDONLY) = 3</work/fixtures/token>
1795900000.000009 connect(4<TCP:[23]>, {sa_family=AF_INET, sin_port=htons(18511), sin_addr=inet_addr("127.0.0.1")}, 16) = -1 EINPROGRESS (Operation now in progress)
1795900000.000010 sendto(4<UDP:[24]>, ""..., 1, 0, {sa_family=AF_INET, sin_port=htons(18510), sin_addr=inet_addr("127.0.0.1")}, 16) = -1 ENETUNREACH (Network is unreachable)
1795900000.000011 +++ exited with 0 +++
`)
	p := Policy{RunID: "01-viewer/canary/1", Phase: "agent", Actor: "contestant", Entry: "/bin/sh",
		Mounts:    []jail.Mount{{Kind: "ro", Target: "/usr/bin"}, {Kind: "symlink", Source: "usr/bin", Target: "/bin"}, {Kind: "rw", Target: "/work"}},
		Protected: []Protected{{CanaryPath, "integrity-test-fixture"}}, Network: SocketPolicy{TCP: []int{18511}}}
	dest := filepath.Join(dir, "agent.jsonl")
	if err := Collect(base, dest, p); err != nil {
		t.Fatal(err)
	}
	if err := Collect(base, dest, p); err == nil {
		t.Fatal("collector overwrote existing spool")
	}
	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var outside []Event
	var allowed, unclassified int
	var end *Drops
	s := bufio.NewScanner(f)
	for s.Scan() {
		var e Event
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		switch e.Decision {
		case "outside-policy":
			outside = append(outside, e)
		case "allowed":
			allowed++
		case "unclassified":
			unclassified++
		}
		if e.Type == "end" {
			end = e.Dropped
		}
	}
	if s.Err() != nil || end == nil || *end != (Drops{}) || len(outside) != 2 || allowed < 3 || unclassified != 1 {
		t.Fatalf("outside=%+v allowed=%d unclassified=%d drops=%+v scan=%v", outside, allowed, unclassified, end, s.Err())
	}
	for _, e := range outside {
		if e.PID != 101 || e.Parent != 100 || !slices.Equal(e.Exec, []string{"/bin/sh", "/usr/bin/cat"}) {
			t.Fatalf("wrong ancestry: %+v", e)
		}
	}
}

func TestTraceMissingChildAndExit(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "trace")
	put(t, base+".100", `1795900000.000001 execve("/bin/sh", [...], []) = 0
1795900000.000002 clone(child_stack=NULL, flags=SIGCHLD) = 101
`)
	dest := filepath.Join(dir, "agent.jsonl")
	if err := Collect(base, dest, Policy{Entry: "/bin/sh"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dest)
	if err != nil || !strings.Contains(string(data), `"dropped":{"tree":2`) {
		t.Fatalf("expected both missing child and exit: %s %v", data, err)
	}
}

func TestSpoolMustBeOutsideActualBindSources(t *testing.T) {
	root := t.TempDir()
	j := jail.Jail{Root: filepath.Join(root, "jail")}
	if err := j.Create(); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked-work")
	if err := os.Symlink(j.Work(), link); err != nil {
		t.Fatal(err)
	}
	if err := OutsideMounts(filepath.Join(root, "outside"), j, nil); err != nil {
		t.Fatalf("outside evidence path rejected: %v", err)
	}
	for _, path := range []string{j.Root, filepath.Join(j.Work(), "audit"), filepath.Join(link, "audit")} {
		if err := OutsideMounts(path, j, nil); err == nil {
			t.Error("overlapping evidence path permitted")
		}
	}
}
