package scrub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/jcs"
)

type transcript struct {
	name   string
	id     string
	parent string
	data   []byte
}

func parseTranscript(name string, b []byte) (transcript, error) {
	t := transcript{name: name, data: b}
	entries := 0
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var row struct {
			Type   string `json:"type"`
			ID     string `json:"id"`
			Parent string `json:"parentSession"`
		}
		if err := json.Unmarshal(line, &row); err != nil || row.Type == "" {
			return t, fmt.Errorf("invalid transcript row")
		}
		if entries == 0 {
			if row.Type != "session" || row.ID == "" {
				return t, fmt.Errorf("missing transcript header")
			}
			t.id, t.parent = row.ID, row.Parent
		} else if row.Type == "session" {
			return t, fmt.Errorf("duplicate transcript header")
		}
		entries++
	}
	if entries == 0 {
		return t, fmt.Errorf("empty transcript")
	}
	return t, nil
}

func (s *source) sessions() ([][]transcript, error) {
	const prefix = "artifacts/sessions/"
	var names []string
	for name := range s.files {
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".jsonl") &&
			path.Base(name) != "changes.jsonl" && !strings.HasPrefix(path.Base(name), ".") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if err := fs.WalkDir(s.root.FS(), strings.TrimSuffix(prefix, "/"), func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(name, ".jsonl") && path.Base(name) != "changes.jsonl" &&
			!strings.HasPrefix(path.Base(name), ".") && s.files[name].Path == "" {
			return fmt.Errorf("session file was not in source manifest")
		}
		if !d.IsDir() && strings.HasSuffix(name, ".jsonl.gz") && s.files[strings.TrimSuffix(name, ".gz")].Path == "" {
			return fmt.Errorf("compressed session lacks an inventoried plain transcript")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var groups [][]transcript
	parents := map[string]int{}
	ids := map[string]bool{}
	byName := map[string]string{}
	subagents := int64(0)
	remaining := maxScan
	for _, name := range names {
		b, err := s.readArtifact(name)
		if err != nil || len(b) > remaining {
			return nil, fmt.Errorf("session source unavailable or exceeds limits")
		}
		remaining -= len(b)
		rel := strings.TrimPrefix(name, prefix)
		t, err := parseTranscript(rel, b)
		if err != nil || ids[t.id] {
			return nil, fmt.Errorf("session source header is invalid or duplicated")
		}
		ids[t.id] = true
		byName[rel] = t.id
		if !strings.Contains(rel, "/") {
			if t.parent != "" {
				return nil, fmt.Errorf("session parent is absent from the inventory")
			}
			parents[strings.TrimSuffix(rel, ".jsonl")] = len(groups)
			groups = append(groups, []transcript{t})
		} else {
			top, _, _ := strings.Cut(rel, "/")
			group, ok := parents[top]
			parentName := path.Dir(rel) + ".jsonl"
			parentID := byName[parentName]
			ref := path.Base(strings.ReplaceAll(t.parent, "\\", "/"))
			if !ok || parentID == "" || t.parent != "" && ref != path.Base(parentName) && t.parent != parentID {
				return nil, fmt.Errorf("session child has no inventoried parent transcript")
			}
			if !strings.HasPrefix(path.Base(rel), "__advisor") {
				subagents++
			}
			groups[group] = append(groups[group], t)
		}
	}
	if count, ok := block(s.record, "usage")["subagents"].(json.Number); ok {
		expected, err := count.Int64()
		if err != nil || expected != subagents {
			return nil, fmt.Errorf("child transcript count differs from record")
		}
	}
	return groups, nil
}

func RunningBinaryDigest() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return executableDigest(p)
}

func executableDigest(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<30 {
		return "", fmt.Errorf("invalid binary shape")
	}
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(f, 1<<30+1)); err != nil || n != st.Size() {
		return "", fmt.Errorf("binary changed while hashing")
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

func (c *candidate) stageReplays(ctx context.Context, s *source) {
	a := c.audit(s.measurement)
	groups, err := s.sessions()
	if err != nil || len(groups) == 0 {
		a.gap("session-inventory", "replay", "session inventory is missing, invalid or incomplete")
		return
	}
	pin := c.opts.Plan.OMP
	if !filepath.IsAbs(pin.Path) || pin.Version != "19.2.1" || !digestRE.MatchString(pin.SHA256) {
		a.gap("omp-dependency", "replay", "pinned omp tool unavailable")
		return
	}
	resolved, err := filepath.EvalSymlinks(pin.Path)
	if err != nil {
		a.gap("omp-dependency", "replay", "pinned omp tool unavailable")
		return
	}
	sum, err := executableDigest(resolved)
	if err != nil || sum != pin.SHA256 {
		a.gap("omp-dependency", "replay", "pinned omp tool unavailable or changed")
		return
	}
	if err := c.opts.Verifier.MkdirAll("scrub/work", 0o700); err != nil {
		a.gap("omp-dependency", "replay", "private omp work directory unavailable")
		return
	}
	dir, err := os.MkdirTemp(filepath.Join(c.opts.Verifier.Path, "scrub", "work"), "replay-")
	if err != nil {
		a.gap("omp-dependency", "replay", "private omp work directory unavailable")
		return
	}
	defer os.RemoveAll(dir)
	command := func(cmdCtx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(cmdCtx, resolved, args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "PI_CODING_AGENT_DIR=" + filepath.Join(dir, "profile"),
			"XDG_CONFIG_HOME=" + dir, "XDG_CACHE_HOME=" + dir, "XDG_DATA_HOME=" + dir, "XDG_STATE_HOME=" + dir,
			"TMPDIR=" + dir, "LANG=C.UTF-8", "NO_COLOR=1"}
		return cmd
	}
	versionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	version, versionErr := command(versionCtx, "--version").Output()
	cancel()
	if versionErr != nil || string(bytes.TrimSpace(version)) != "omp/"+pin.Version {
		a.gap("omp-dependency", "replay", "pinned omp version did not match")
		return
	}
	run := func(args ...string) error {
		cmdCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		// OMP diagnostics can contain filenames or session values.
		return command(cmdCtx, args...).Run()
	}
	for i, group := range groups {
		mainDir := filepath.Join(dir, fmt.Sprintf("in-%d", i+1))
		outDir := filepath.Join(dir, fmt.Sprintf("out-%d", i+1))
		loc := fmt.Sprintf("replay:%d", i+1)
		mainPath := filepath.Join(mainDir, filepath.FromSlash(group[0].name))
		var originals []Entry
		for _, t := range group {
			dest := filepath.Join(mainDir, filepath.FromSlash(t.name))
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				a.gap("session-copy", loc, "private session copy failed")
				return
			}
			if err := os.WriteFile(dest, t.data, 0o600); err != nil {
				a.gap("session-copy", loc, "private session copy failed")
				return
			}
			originals = append(originals, Entry{t.name, int64(len(t.data)), digest(t.data)})
		}
		if err := run("anonymize", mainPath, "--out", outDir); err != nil {
			a.gap("omp-anonymize", loc, "omp anonymize failed")
			continue
		}
		sums, err := c.inspectAnonymized(outDir, group, loc)
		if err != nil {
			a.gap("omp-output", loc, "anonymized sessions are unreadable or incomplete")
			continue
		}
		originalSum, _ := jcs.SHA256Key(originals)
		anon, _ := jcs.SHA256Key(sums)
		evidence := ReplayEvidence{Binary: sum, Version: pin.Version, Source: originalSum, Anonymized: anon}
		for n, name := range sums {
			htmlPath := filepath.Join(dir, fmt.Sprintf("export-%d-%d.html", i+1, n+1))
			from := filepath.Join(outDir, filepath.FromSlash(name.Path))
			err := run("--session-dir", filepath.Join(dir, "profile", "sessions"), "--no-tools", "--offline",
				"--no-extensions", "--no-skills", "--no-context-files", "--export", from, htmlPath)
			if err != nil {
				a.gap("omp-export", loc, "omp HTML export failed")
				continue
			}
			private, err := os.OpenRoot(dir)
			if err != nil {
				a.gap("omp-output", loc, "omp export is unreadable")
				continue
			}
			b, err := readFile(private, filepath.Base(htmlPath), maxFile)
			private.Close()
			if err != nil || len(b) == 0 {
				a.gap("omp-output", loc, "omp export is unreadable")
				continue
			}
			c.write(fmt.Sprintf("replay/session-%d-%d.html", i+1, n+1), b, true)
			evidence.HTML = digest(b)
			c.report.Replay = append(c.report.Replay, evidence)
		}
	}
	fresh, err := executableDigest(resolved)
	if err != nil || fresh != sum {
		a.gap("omp-dependency", "replay", "pinned omp tool changed during replay")
	}
}

func (c *candidate) inspectAnonymized(dir string, group []transcript, locator string) ([]Entry, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	ids := map[string]bool{}
	for _, t := range group {
		ids[t.id] = true
	}
	var files []Entry
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if name != "session.jsonl" && !strings.HasPrefix(name, "subagents/") ||
			!strings.HasSuffix(name, ".jsonl") || len(files) >= len(group) {
			return fmt.Errorf("unexpected anonymizer output")
		}
		b, err := readFile(root, name, maxFile)
		if err != nil {
			return err
		}
		t, err := parseTranscript(name, b)
		if err != nil || !ids[t.id] || name == "session.jsonl" && t.id != group[0].id {
			return fmt.Errorf("unexpected anonymized transcript")
		}
		delete(ids, t.id)
		loc := fmt.Sprintf("%s/anonymized:%d", locator, len(files)+1)
		sum := digest(b)
		a := c.audit(sum)
		a.mockPaths = true
		a.text([]byte(name), loc+"/path", 0)
		a.content(name, b, loc, 0, false, false)
		files = append(files, Entry{name, int64(len(b)), sum})
		return nil
	})
	if err != nil || len(ids) != 0 {
		return nil, fmt.Errorf("anonymizer did not return all sessions")
	}
	return files, nil
}
