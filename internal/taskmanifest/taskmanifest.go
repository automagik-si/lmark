// Package taskmanifest writes and reads tasks/<task>/task.json and environment.lock.json (RFC-0004 sections 8-9).
//
// task_version = "sha256:" + sha256(JCS({prompt_sha256, starter_tree_sha256, environment})). The hidden set hash is
// recorded but is not part of task_version. A tree hash is the sha256 of the sorted "<sha256>  <path>\n" lines of
// every file (paths relative to the tree root with "/" separators, sorted by their bytes; a symlink hashes as
// "symlink:<target>").
package taskmanifest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/keys"
)

// FixtureBudget is the RFC-0004 fixture size budget in bytes (recorded, not enforced: lead decision 6).
const FixtureBudget = 10_000_000

// TreeRule describes the tree hash.
const TreeRule = "sha256 of the sorted '<sha256>  <path>\\n' lines of every file"

// SHA256File hashes a file.
func SHA256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// Entry is one file of a tree listing.
type Entry struct {
	Path   string
	SHA256 string
	Bytes  int64
}

// Listing lists every regular file and symlink under root, sorted by path bytes.
func Listing(root string) ([]Entry, error) {
	var out []Entry
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			s := sha256.Sum256([]byte("symlink:" + t))
			out = append(out, Entry{rel, hex.EncodeToString(s[:]), int64(len(t))})
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		h, n, err := SHA256File(p)
		if err != nil {
			return err
		}
		out = append(out, Entry{rel, h, n})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// TreeSHA256 is the tree hash of a listing.
func TreeSHA256(l []Entry) string {
	h := sha256.New()
	for _, e := range l {
		fmt.Fprintf(h, "%s  %s\n", e.SHA256, e.Path)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func version(timeout time.Duration, pattern string, argv ...string) (string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output()
	if err != nil && len(out) == 0 {
		return "", ""
	}
	m := regexp.MustCompile(pattern).FindStringSubmatch(string(out))
	if m == nil {
		return "", strings.TrimSpace(string(out))
	}
	return m[1], strings.TrimSpace(string(out))
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func tool(path, ver string) map[string]any {
	h, _, err := SHA256File(path)
	var sha any = h
	if err != nil {
		sha = nil
	}
	return map[string]any{"version": orNil(ver), "path": jail.Tilde(path), "binary_sha256": sha}
}

// EnvironmentLock measures the pinned runtime of the task environment now.
func EnvironmentLock(tc jail.Toolchain) map[string]any {
	lock := map[string]any{"schema": "lmark-environment-lock/1", "isolation": "bubblewrap"}
	var missing []any
	nodeBin := filepath.Join(tc.NodeDir, "bin/node")
	v, _ := version(30*time.Second, `v(\d+\.\d+\.\d+)`, nodeBin, "--version")
	node := tool(nodeBin, v)
	node["path"] = jail.Tilde(tc.NodeDir)
	lock["node"] = node
	var chrom string
	for _, d := range tc.Playwright {
		if strings.HasPrefix(filepath.Base(d), "chromium-") {
			chrom = d
		}
	}
	exe := filepath.Join(chrom, "chrome-linux64/chrome")
	if _, err := os.Stat(exe); chrom != "" && err == nil {
		v, raw := version(60*time.Second, `(\d+\.\d+\.\d+\.\d+)`, exe, "--version")
		c := tool(exe, v)
		product := strings.TrimSpace(strings.TrimSuffix(raw, v))
		c["product"] = orNil(product)
		c["playwright_build"] = filepath.Base(chrom)
		c["path"] = jail.Tilde(chrom)
		for _, d := range tc.Playwright {
			if strings.Contains(filepath.Base(d), "headless_shell") {
				matches, _ := filepath.Glob(filepath.Join(d, "*/chrome-headless-shell"))
				if len(matches) > 0 {
					hv, _ := version(60*time.Second, `(\d+\.\d+\.\d+\.\d+)`, matches[0], "--version")
					hs := tool(matches[0], hv)
					hs["path"] = jail.Tilde(d)
					c["headless_shell"] = hs
				}
			}
		}
		lock["chromium"] = c
	} else {
		lock["chromium"] = nil
		missing = append(missing, map[string]any{"field": "chromium", "reason": "no Playwright Chromium build found to pin"})
	}
	py, _ := filepath.EvalSymlinks("/usr/bin/python3")
	v, _ = version(30*time.Second, `Python (\d+\.\d+\.\d+)`, py, "--version")
	lock["python3"] = tool(py, v)
	g, _ := filepath.EvalSymlinks("/usr/bin/git")
	v, _ = version(30*time.Second, `git version (\S+)`, g, "--version")
	lock["git"] = tool(g, v)
	lock["jail"] = map[string]any{"kind": "bubblewrap", "version": orNil(jail.BwrapVersion())}
	lock["runtime_digest"] = RuntimeDigest(lock)
	if missing != nil {
		lock["missing"] = missing
	}
	return lock
}

func pick(v any, extra ...string) any {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return nil
	}
	out := map[string]any{"version": m["version"], "binary_sha256": m["binary_sha256"]}
	for _, k := range extra {
		out[k] = pick(m[k])
	}
	return out
}

// RuntimeDigest is the toolchain digest of an environment lock: versions and binary hashes of Node, Chromium (and
// its headless shell), Python 3, git, and the jail kind and version.
func RuntimeDigest(lock map[string]any) string {
	d, _ := jcs.SHA256Key(map[string]any{
		"node":     pick(lock["node"]),
		"chromium": pick(lock["chromium"], "headless_shell"),
		"python3":  pick(lock["python3"]),
		"git":      pick(lock["git"]),
		"jail":     lock["jail"],
	})
	return d
}

// MainCheckout is the main lmark checkout, where the hidden set lives on the build host (never copied).
func MainCheckout() string {
	if p := os.Getenv("LMARK_MAIN_CHECKOUT"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "workspace/repos/lmark")
}

// Build measures the task manifest and the environment lock.
func Build(repo, task string, tc jail.Toolchain, hiddenDir string) (map[string]any, map[string]any, error) {
	tdir := filepath.Join(repo, "tasks", task)
	psha, pbytes, err := SHA256File(filepath.Join(tdir, "PROMPT.md"))
	if err != nil {
		return nil, nil, err
	}
	listing, err := Listing(filepath.Join(tdir, "starter"))
	if err != nil {
		return nil, nil, err
	}
	var starterBytes, fixturesBytes int64
	for _, e := range listing {
		starterBytes += e.Bytes
		if strings.HasPrefix(e.Path, "fixtures/") {
			fixturesBytes += e.Bytes
		}
	}
	lock := EnvironmentLock(tc)
	if hiddenDir == "" {
		hiddenDir = filepath.Join(MainCheckout(), "tasks", task, "hidden")
	}
	m := map[string]any{
		"id":                    task,
		"prompt_path":           "tasks/" + task + "/PROMPT.md",
		"prompt_sha256":         psha,
		"prompt_bytes":          pbytes,
		"starter_tree_sha256":   TreeSHA256(listing),
		"starter_files":         len(listing),
		"starter_bytes":         starterBytes,
		"fixtures_bytes":        fixturesBytes,
		"fixtures_budget_bytes": FixtureBudget,
		"environment": map[string]any{
			"node":           nested(lock, "node", "version"),
			"chromium":       nested(lock, "chromium", "version"),
			"runtime_digest": lock["runtime_digest"],
		},
		"hidden_set_sha256": nil,
		"tree_hash_rule":    TreeRule,
	}
	if st, err := os.Stat(hiddenDir); err == nil && st.IsDir() {
		hl, err := Listing(hiddenDir)
		if err != nil {
			return nil, nil, err
		}
		m["hidden_set_sha256"] = TreeSHA256(hl)
	} else {
		m["missing"] = []any{map[string]any{"field": "hidden_set_sha256", "reason": "no hidden set at " + jail.Tilde(hiddenDir)}}
	}
	n, _ := jcs.Normalize(m)
	tv, err := keys.TaskVersion(n.(map[string]any))
	if err != nil {
		return nil, nil, err
	}
	m["task_version"] = tv
	return m, lock, nil
}

func nested(m map[string]any, k1, k2 string) any {
	if x, ok := m[k1].(map[string]any); ok {
		return x[k2]
	}
	return nil
}

// WriteJSON writes v with one-space indent and a trailing newline.
func WriteJSON(path string, v any) error {
	data, err := MarshalJSON(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// MarshalJSON is one-space-indented JSON without HTML escaping, with a trailing newline.
func MarshalJSON(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// Write builds and writes both files.
func Write(repo, task string, tc jail.Toolchain, hiddenDir string) (map[string]any, map[string]any, error) {
	m, lock, err := Build(repo, task, tc, hiddenDir)
	if err != nil {
		return nil, nil, err
	}
	tdir := filepath.Join(repo, "tasks", task)
	if err := WriteJSON(filepath.Join(tdir, "task.json"), m); err != nil {
		return nil, nil, err
	}
	return m, lock, WriteJSON(filepath.Join(tdir, "environment.lock.json"), lock)
}

// Load reads both files.
func Load(repo, task string) (map[string]any, map[string]any, error) {
	tdir := filepath.Join(repo, "tasks", task)
	var m, lock map[string]any
	for p, dst := range map[string]*map[string]any{"task.json": &m, "environment.lock.json": &lock} {
		data, err := os.ReadFile(filepath.Join(tdir, p))
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w (run lmark task-manifest --task %s)", p, err, task)
		}
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.UseNumber()
		if err := dec.Decode(dst); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", p, err)
		}
	}
	return m, lock, nil
}
