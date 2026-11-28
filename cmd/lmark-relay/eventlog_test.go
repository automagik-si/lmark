package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A log moved aside while the relay runs: the next lines go to a new file at the log path.
func TestLogMovedAside(t *testing.T) {
	old := logRecheck
	logRecheck = 0
	defer func() { logRecheck = old }()
	path := filepath.Join(t.TempDir(), "state", "relay.jsonl")
	seen := make(chan struct{}, 8)
	l, err := openEventLog(path, func([]byte) { seen <- struct{}{} }, nil)
	if err != nil {
		t.Fatal(err)
	}
	wait := func() {
		t.Helper()
		select {
		case <-seen:
		case <-time.After(5 * time.Second):
			t.Fatal("line not written")
		}
	}
	l.emit("a", nil)
	wait()
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	l.emit("b", nil)
	wait()
	if err := os.Rename(path, path+".2"); err != nil {
		t.Fatal(err)
	}
	l.emit("c", nil)
	l.Close()
	l.emit("after close", nil) // dropped, no panic
	for name, want := range map[string]string{path + ".1": "a", path + ".2": "b", path: "c"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) != 1 || !strings.HasPrefix(lines[0], `{"ev":"`+want+`","t":`) {
			t.Fatalf("%s: %q", filepath.Base(name), raw)
		}
	}
}
