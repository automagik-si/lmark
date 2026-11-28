// Package nullagent is the null agent (RFC-0003 section 12). It runs in the jail in place of omp, with omp's argv
// shape: `lmark null-agent --profile bench --session-dir <dir> "<message>"`.
//
// It takes the positional message, writes the received bytes to <session-dir>/received-message.txt and a
// one-message session.jsonl in omp's format (so the runner's byte check reads it exactly as it reads an omp session),
// writes nothing to the workspace, and exits 0.
package nullagent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Version is the null agent's behaviour version (RFC-0003 section 12); bump it when what it writes changes.
const Version = "1"

var valueFlags = map[string]bool{"--profile": true, "--model": true, "--thinking": true, "--session-dir": true,
	"--approval-mode": true, "--cwd": true, "--mode": true, "--config": true, "--add-dir": true, "--smol": true,
	"--slow": true, "--plan": true, "--tools": true, "--max-time": true, "--max-cost": true}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Main runs the null agent on argv (without the program name) and returns its exit code.
func Main(argv []string) int {
	var sessionDir, message string
	haveMessage := false
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if valueFlags[a] {
			if a == "--session-dir" && i+1 < len(argv) {
				sessionDir = argv[i+1]
			}
			i++
			continue
		}
		if !strings.HasPrefix(a, "--") {
			message, haveMessage = a, true
		}
	}
	if sessionDir == "" {
		fmt.Fprintln(os.Stderr, "null agent: no --session-dir")
		return 2
	}
	now := time.Now().UTC()
	ts := now.Format("2006-01-02T15:04:05.000Z")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "null agent:", err)
		return 2
	}
	id := uuid()
	if haveMessage {
		if err := os.WriteFile(filepath.Join(sessionDir, "received-message.txt"), []byte(message), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "null agent:", err)
			return 2
		}
	}
	cwd, _ := os.Getwd()
	events := []any{map[string]any{"type": "session", "version": 3, "id": id, "timestamp": ts, "cwd": cwd,
		"agent": "lmark-null-agent"}}
	if haveMessage {
		events = append(events, map[string]any{"type": "message", "id": "u1", "parentId": nil, "timestamp": ts,
			"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": message}},
				"timestamp": now.UnixMilli()}})
	}
	name := strings.NewReplacer(":", "-", ".", "-").Replace(ts) + "_" + id + ".jsonl"
	f, err := os.Create(filepath.Join(sessionDir, name))
	if err != nil {
		fmt.Fprintln(os.Stderr, "null agent:", err)
		return 2
	}
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	for _, e := range events {
		_ = enc.Encode(e)
	}
	f.Close()
	fmt.Printf("null agent: received %d bytes; exiting 0\n", len(message))
	return 0
}
