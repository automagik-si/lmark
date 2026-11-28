package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"automagik.si/lmark/internal/taskmanifest"
)

// TS is a time that encodes as null when zero and as ISO 8601 UTC with milliseconds otherwise.
type TS struct{ time.Time }

// ISO is the record's time format.
func ISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// MarshalJSON encodes null for the zero time.
func (t TS) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(ISO(t.Time))
}

// UnmarshalJSON reads null or an RFC 3339 time.
func (t *TS) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		t.Time = time.Time{}
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.Parse(time.RFC3339Nano, s)
	t.Time = v
	return err
}

// V is the record value: an ISO string or nil.
func (t TS) V() any {
	if t.IsZero() {
		return nil
	}
	return ISO(t.Time)
}

// RepoRoot finds the lmark repo: LMARK_REPO, else the directory above the binary's bin/, else upward from the
// working directory, wherever go.mod names module automagik.si/lmark.
func RepoRoot() (string, error) {
	isRepo := func(d string) bool {
		b, err := os.ReadFile(filepath.Join(d, "go.mod"))
		return err == nil && bytes.Contains(b, []byte("module automagik.si/lmark"))
	}
	if d := os.Getenv("LMARK_REPO"); d != "" {
		if isRepo(d) {
			return d, nil
		}
		return "", fmt.Errorf("LMARK_REPO=%s is not the lmark repo", d)
	}
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			if d := filepath.Dir(filepath.Dir(r)); isRepo(d) {
				return d, nil
			}
		}
	}
	d, _ := os.Getwd()
	for d != "/" && d != "" {
		if isRepo(d) {
			return d, nil
		}
		d = filepath.Dir(d)
	}
	return "", fmt.Errorf("lmark repo not found (set LMARK_REPO)")
}

func git(repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// RunnerCommit is the repo HEAD and whether the tree has changes or untracked files.
func RunnerCommit(repo string) (string, bool) {
	head, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	st, _ := git(repo, "status", "--porcelain", "--untracked-files=all")
	return head, st != ""
}

// Store is the run store: LMARK_RUN_STORE, default ~/.local/share/lmark/runs (outside the repo and every jail).
func Store() string {
	if d := os.Getenv("LMARK_RUN_STORE"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/share/lmark/runs")
}

// JailRoot holds the per-run jail directories: LMARK_JAIL_ROOT, default ~/.local/share/lmark/jails.
func JailRoot() string {
	if d := os.Getenv("LMARK_JAIL_ROOT"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/share/lmark/jails")
}

// Logger writes timestamped lines to stdout and to a file.
type Logger struct {
	mu   sync.Mutex
	path string
}

// Printf logs one line.
func (l *Logger) Printf(format string, a ...any) {
	line := time.Now().UTC().Format("2006-01-02T15:04:05Z") + " " + fmt.Sprintf(format, a...)
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Println(line)
	if l.path != "" {
		_ = os.MkdirAll(filepath.Dir(l.path), 0o755)
		if f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, line)
			f.Close()
		}
	}
}

// writeJSON writes v atomically with one-space indent.
func writeJSON(path string, v any) error {
	data, err := taskmanifest.MarshalJSON(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

// copyTree copies src into dst preserving modes and symlinks (like cp -a for files, dirs and links).
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case d.Type().IsRegular():
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			return os.Chtimes(target, info.ModTime(), info.ModTime())
		}
		return nil
	})
}

func sha256File(p string) string {
	h, _, err := taskmanifest.SHA256File(p)
	if err != nil {
		return ""
	}
	return h
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func shaOrNil(s string) any {
	if len(s) == 64 {
		return s
	}
	return nil
}

func lastN(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
