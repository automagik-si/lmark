// Package runstore manages runs, evaluations, judge reports, media, and votes under ~/.lmark.
package runstore

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"automagik.si/lmark/internal/config"
)

type HardwareInfo struct {
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	CPU     string `json:"cpu,omitempty"`
	RAMGiB  int    `json:"ram_gib,omitempty"`
	GPU     string `json:"gpu,omitempty"`
	GPUVRAM string `json:"gpu_vram,omitempty"`
}

type RunMeta struct {
	ID             string       `json:"id"`
	Task           string       `json:"task"`
	User           string       `json:"user"`
	Harness        string       `json:"harness"`
	HarnessVersion string       `json:"harness_version,omitempty"`
	Model          string       `json:"model"`
	Effort         string       `json:"effort,omitempty"`
	Command        string       `json:"command,omitempty"`
	StartedAt      time.Time    `json:"started_at"`
	EndedAt        time.Time    `json:"ended_at"`
	WallSeconds    float64      `json:"wall_s"`
	ExitCode       int          `json:"exit_code"`
	FilesChanged   int          `json:"files_changed"`
	SourceLOC      int          `json:"source_loc"`
	Commits        int          `json:"commits"`
	Hardware       HardwareInfo `json:"hardware"`
	SubmittedURL   string       `json:"submitted_url,omitempty"`
}

// SystemKey uniquely identifies the evaluated configuration for leaderboard grouping.
func (m RunMeta) SystemKey() string {
	parts := []string{m.User, m.Harness, m.Model}
	if m.Effort != "" {
		parts = append(parts, m.Effort)
	}
	return strings.Join(parts, " / ")
}

type EvalReport struct {
	RunID          string   `json:"run_id"`
	Task           string   `json:"task"`
	EvaluatedAt    time.Time `json:"evaluated_at"`
	Passed         bool     `json:"passed"`
	FailureReason  string   `json:"failure_reason,omitempty"`
	InstallExit    int      `json:"install_exit"`
	BuildExit      int      `json:"build_exit"`
	BuildSeconds   float64  `json:"build_s"`
	TestExit       int      `json:"test_exit"`
	TestsPassed    int      `json:"tests_passed"`
	TestsFailed    int      `json:"tests_failed"`
	HTTPStatus     int      `json:"http_status"`
	ConsoleErrors  []string `json:"console_errors"`
	PageErrors     []string `json:"page_errors"`
	NonBlankRatio  float64  `json:"non_blank_ratio"`
	DesktopOvfPx   int      `json:"desktop_overflow_px"`
	MobileOvfPx    int      `json:"mobile_overflow_px"`
	TransferKiB    float64  `json:"transfer_kib"`
	AvgFPS         float64  `json:"avg_fps,omitempty"`
	P95FrameMs     float64  `json:"p95_frame_ms,omitempty"`
	StepModeOK     *bool    `json:"step_mode_ok,omitempty"`
	VideoFile      string   `json:"video_file,omitempty"`
	Screenshots    []string `json:"screenshots,omitempty"`
}

type CriterionScore struct {
	ID       string   `json:"id"`
	Score    float64  `json:"score"` // 0..10
	Weight   float64  `json:"weight,omitempty"`
	Notes    string   `json:"notes"`
	Evidence []string `json:"evidence,omitempty"`
}

type JudgeReport struct {
	RunID        string           `json:"run_id"`
	JudgeHarness string           `json:"judge_harness"`
	JudgeModel   string           `json:"judge_model"`
	JudgedAt     time.Time        `json:"judged_at"`
	Overall      float64          `json:"overall"` // 0..100
	Summary      string           `json:"summary"`
	Strengths    []string         `json:"strengths,omitempty"`
	Issues       []string         `json:"issues,omitempty"`
	Criteria     []CriterionScore `json:"criteria"`
}

type VoteRecord struct {
	ID        string    `json:"id"`
	Task      string    `json:"task"`
	RunA      string    `json:"run_a"`
	RunB      string    `json:"run_b"`
	Outcome   string    `json:"outcome"` // "A" | "B" | "tie" | "both_bad"
	Voter     string    `json:"voter"`
	CreatedAt time.Time `json:"created_at"`
}

type RunBundle struct {
	Meta  RunMeta      `json:"meta"`
	Eval  *EvalReport  `json:"eval,omitempty"`
	Judge *JudgeReport `json:"judge,omitempty"`
	Dir   string       `json:"-"`
}

type Store struct {
	Root string
}

func OpenDefault() (*Store, error) {
	home, err := config.HomeDir()
	if err != nil {
		return nil, err
	}
	return Open(home)
}

func Open(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o755); err != nil {
		return nil, err
	}
	return &Store{Root: root}, nil
}

func (s *Store) RunsDir() string {
	return filepath.Join(s.Root, "runs")
}

func (s *Store) VotesPath() string {
	return filepath.Join(s.Root, "votes.jsonl")
}

func (s *Store) NewRunDir(taskID, harnessID, model string) (string, string, error) {
	ts := time.Now().Format("20060102-150405")
	slug := fmt.Sprintf("%s_%s_%s", ts, cleanSlug(harnessID), cleanSlug(model))
	runID := taskID + "/" + slug
	dir := filepath.Join(s.RunsDir(), taskID, slug)
	if err := os.MkdirAll(filepath.Join(dir, "workspace"), 0o755); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Join(dir, "screenshots"), 0o755); err != nil {
		return "", "", err
	}
	return runID, dir, nil
}

func (s *Store) RunDir(runID string) (string, error) {
	runID = strings.Trim(filepath.ToSlash(strings.TrimSpace(runID)), "/")
	if runID == "" || strings.Contains(runID, "..") {
		return "", fmt.Errorf("invalid run ID %q", runID)
	}
	// Exact path <task>/<slug>
	cand := filepath.Join(s.RunsDir(), filepath.FromSlash(runID))
	if st, err := os.Stat(cand); err == nil && st.IsDir() {
		return cand, nil
	}
	// Allow passing just <slug> or a suffix match
	runs, err := s.List("")
	if err != nil {
		return "", err
	}
	var matches []RunBundle
	for _, r := range runs {
		if r.Meta.ID == runID || strings.HasSuffix(r.Meta.ID, "/"+runID) || strings.Contains(r.Meta.ID, runID) {
			matches = append(matches, r)
		}
	}
	if len(matches) == 1 {
		return matches[0].Dir, nil
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("ambiguous run ID %q (%d matches)", runID, len(matches))
	}
	return "", fmt.Errorf("run %q not found", runID)
}

func (s *Store) SaveMeta(dir string, m RunMeta) error {
	return writeJSON(filepath.Join(dir, "meta.json"), m)
}

func (s *Store) SaveEval(dir string, e EvalReport) error {
	return writeJSON(filepath.Join(dir, "eval.json"), e)
}

func (s *Store) SaveJudge(dir string, j JudgeReport) error {
	return writeJSON(filepath.Join(dir, "judge.json"), j)
}

func (s *Store) Load(runID string) (RunBundle, error) {
	dir, err := s.RunDir(runID)
	if err != nil {
		return RunBundle{}, err
	}
	return s.loadDir(dir)
}

func (s *Store) loadDir(dir string) (RunBundle, error) {
	var b RunBundle
	b.Dir = dir
	if err := readJSON(filepath.Join(dir, "meta.json"), &b.Meta); err != nil {
		return RunBundle{}, err
	}
	var ev EvalReport
	if err := readJSON(filepath.Join(dir, "eval.json"), &ev); err == nil {
		b.Eval = &ev
	}
	var jr JudgeReport
	if err := readJSON(filepath.Join(dir, "judge.json"), &jr); err == nil {
		b.Judge = &jr
	}
	return b, nil
}

func (s *Store) List(taskFilter string) ([]RunBundle, error) {
	root := s.RunsDir()
	taskDirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []RunBundle
	for _, td := range taskDirs {
		if !td.IsDir() {
			continue
		}
		if taskFilter != "" && td.Name() != taskFilter {
			continue
		}
		runDirs, err := os.ReadDir(filepath.Join(root, td.Name()))
		if err != nil {
			continue
		}
		for _, rd := range runDirs {
			if !rd.IsDir() {
				continue
			}
			b, err := s.loadDir(filepath.Join(root, td.Name(), rd.Name()))
			if err != nil {
				continue
			}
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Meta.StartedAt.After(out[j].Meta.StartedAt)
	})
	return out, nil
}

func (s *Store) AppendVote(v VoteRecord) error {
	f, err := os.OpenFile(s.VotesPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

func (s *Store) ListVotes(taskFilter string) ([]VoteRecord, error) {
	f, err := os.Open(s.VotesPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []VoteRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var v VoteRecord
		if err := json.Unmarshal([]byte(line), &v); err == nil {
			if taskFilter == "" || v.Task == taskFilter {
				out = append(out, v)
			}
		}
	}
	return out, sc.Err()
}

func cleanSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "default"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-.")
	if len(res) > 36 {
		res = res[:36]
	}
	if res == "" {
		return "default"
	}
	return res
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func readJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
