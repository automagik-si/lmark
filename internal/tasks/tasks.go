// Package tasks loads built-in and repo benchmark task definitions.
package tasks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type VideoSpec struct {
	Mode      string `json:"mode"`       // "bench" or "walkthrough"
	Query     string `json:"query"`      // e.g. "?bench=1&seed=42"
	DurationS int    `json:"duration_s"` // target capture seconds
	FPS       int    `json:"fps"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type Task struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"` // "game" | "app" | "custom"
	Summary    string    `json:"summary"`
	PromptFile string    `json:"prompt_file"`
	RubricFile string    `json:"rubric_file"`
	StarterDir string    `json:"starter_dir,omitempty"`
	Video      VideoSpec `json:"video"`
	StepQuery  string    `json:"step_query,omitempty"`

	Dir    string `json:"-"`
	Prompt string `json:"-"`
	Rubric string `json:"-"`
}

// FindTasksDir locates the tasks/ directory from LMARK_TASKS_DIR, cwd, or executable parent.
func FindTasksDir() string {
	if v := strings.TrimSpace(os.Getenv("LMARK_TASKS_DIR")); v != "" {
		if st, err := os.Stat(v); err == nil && st.IsDir() {
			return v
		}
	}
	cands := []string{"tasks"}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		cands = append(cands, filepath.Join(d, "tasks"), filepath.Join(d, "..", "tasks"))
	}
	if wd, err := os.Getwd(); err == nil {
		cur := wd
		for i := 0; i < 4; i++ {
			cands = append(cands, filepath.Join(cur, "tasks"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	for _, c := range cands {
		if hasTaskDefs(c) {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	return ""
}

func hasTaskDefs(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "task.json")); err == nil {
			return true
		}
	}
	return false
}

func List() ([]Task, error) {
	dir := FindTasksDir()
	if dir == "" {
		return nil, fmt.Errorf("tasks directory not found (set LMARK_TASKS_DIR or run from lmark repo)")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Task
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		t, err := loadFromDir(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func Load(idOrPromptPath string) (Task, error) {
	// Support passing a custom markdown prompt file directly
	if st, err := os.Stat(idOrPromptPath); err == nil && !st.IsDir() {
		raw, err := os.ReadFile(idOrPromptPath)
		if err != nil {
			return Task{}, err
		}
		base := strings.TrimSuffix(filepath.Base(idOrPromptPath), filepath.Ext(idOrPromptPath))
		return Task{
			ID:      sanitizeID(base),
			Title:   base,
			Kind:    "custom",
			Summary: "Custom prompt from " + idOrPromptPath,
			Prompt:  string(raw),
			Rubric:  defaultCustomRubric,
			Video:   VideoSpec{Mode: "walkthrough", DurationS: 12, FPS: 20, Width: 1280, Height: 720},
		}, nil
	}
	dir := FindTasksDir()
	if dir == "" {
		return Task{}, fmt.Errorf("tasks directory not found for task %q", idOrPromptPath)
	}
	return loadFromDir(filepath.Join(dir, idOrPromptPath))
}

func loadFromDir(td string) (Task, error) {
	raw, err := os.ReadFile(filepath.Join(td, "task.json"))
	if err != nil {
		return Task{}, err
	}
	var t Task
	if err := json.Unmarshal(raw, &t); err != nil {
		return Task{}, err
	}
	t.Dir = td
	if t.ID == "" {
		t.ID = filepath.Base(td)
	}
	pf := t.PromptFile
	if pf == "" {
		pf = "PROMPT.md"
	}
	pBytes, err := os.ReadFile(filepath.Join(td, pf))
	if err != nil {
		return Task{}, fmt.Errorf("read prompt for %s: %w", t.ID, err)
	}
	t.Prompt = string(pBytes)

	rf := t.RubricFile
	if rf == "" {
		rf = "rubric.md"
	}
	if rBytes, err := os.ReadFile(filepath.Join(td, rf)); err == nil {
		t.Rubric = string(rBytes)
	} else {
		t.Rubric = defaultCustomRubric
	}
	if t.Video.Width == 0 {
		t.Video.Width = 1280
	}
	if t.Video.Height == 0 {
		t.Video.Height = 720
	}
	if t.Video.FPS == 0 {
		t.Video.FPS = 20
	}
	if t.Video.DurationS == 0 {
		t.Video.DurationS = 16
	}
	return t, nil
}

func sanitizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "custom"
	}
	return res
}

const defaultCustomRubric = `# Custom Task — Judge Rubric

Score each criterion from 0 to 10 with file:line evidence:
1. **correctness** (weight 3): Meets every requirement in PROMPT.md and works cleanly.
2. **visual_and_ux** (weight 2): Visual polish, layout, responsiveness, and usability.
3. **architecture** (weight 2): Clean code organization, modularity, and maintainability.
4. **tests_and_reliability** (weight 2): Automated tests, edge cases, and error-free runtime.
`
