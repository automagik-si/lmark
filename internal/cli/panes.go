package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

type paneResultSummary struct {
	Scene        string  `json:"scene"`
	RunID        string  `json:"run_id,omitempty"`
	Passed       bool    `json:"passed"`
	Evaled       bool    `json:"evaled"`
	AvgFPS       float64 `json:"avg_fps,omitempty"`
	Realtime     bool    `json:"realtime"`
	WallS        float64 `json:"wall_s,omitempty"`
	SubmittedURL string  `json:"submitted_url,omitempty"`
	Error        string  `json:"error,omitempty"`
}

func writePaneSummaryIfActive(res paneResultSummary) {
	dir := strings.TrimSpace(os.Getenv("REALISM_BENCH_SUITE_DIR"))
	if dir == "" || res.Scene == "" {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, res.Scene+".json"), raw, 0o644)
}

type SuitePaneOpts struct {
	Harness     string
	Profile     string
	Model       string
	Effort      string
	User        string
	CustomCmd   string
	Yolo        bool
	Headless    bool
	DisableHUD  bool
	NoEval      bool
	NoSubmit    bool
	ForceSub    bool
	VideoSec    int
	Spawner     string // auto | tmux | wezterm | kitty | iterm | terminal | ghostty
	IsLocal     bool
	CostUSD     float64
	PowerCmd    string
	Watts       float64
	KWhRate     float64
	VLLMMetrics string
}

type PaneJob struct {
	SceneID string
	Label   string
	Title   string
	Args    []string
}

func sceneShortLabel(id string) string {
	switch id {
	case "r-rain-window":
		return "R1"
	case "r-glass-counter":
		return "R2"
	case "r-wet-lot":
		return "R3"
	case "dusk-regatta":
		return "C1"
	case "last-call":
		return "C2"
	default:
		u := strings.ToUpper(id)
		if len(u) > 4 {
			return u[:4]
		}
		return u
	}
}

func BuildPaneJobs(sceneIDs []string, opts SuitePaneOpts) []PaneJob {
	jobs := make([]PaneJob, 0, len(sceneIDs))
	for _, id := range sceneIDs {
		lbl := sceneShortLabel(id)
		args := []string{"run", id, "--harness", opts.Harness}
		if opts.Profile != "" {
			args = append(args, "--profile", opts.Profile)
		}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Effort != "" {
			args = append(args, "--effort", opts.Effort)
		}
		if opts.User != "" {
			args = append(args, "--user", opts.User)
		}
		if opts.CustomCmd != "" {
			args = append(args, "--cmd", opts.CustomCmd)
		}
		if !opts.Yolo {
			args = append(args, "--yolo=false")
		}
		if opts.Headless {
			args = append(args, "--headless")
		}
		if opts.DisableHUD {
			args = append(args, "--no-hud")
		}
		if opts.NoEval {
			args = append(args, "--no-eval")
		}
		if opts.NoSubmit {
			args = append(args, "--no-submit")
		} else if opts.ForceSub {
			args = append(args, "--submit")
		}
		if opts.VideoSec > 0 {
			args = append(args, "--video-seconds", fmt.Sprintf("%d", opts.VideoSec))
		}
		if opts.IsLocal {
			args = append(args, "--local")
		}
		if opts.CostUSD > 0 {
			args = append(args, "--cost-usd", fmt.Sprintf("%.5f", opts.CostUSD))
		}
		if opts.PowerCmd != "" {
			args = append(args, "--power-cmd", opts.PowerCmd)
		}
		if opts.Watts > 0 {
			args = append(args, "--watts", fmt.Sprintf("%.2f", opts.Watts))
		}
		if opts.KWhRate > 0 && opts.KWhRate != 0.15 {
			args = append(args, "--kwh-rate", fmt.Sprintf("%.4f", opts.KWhRate))
		}
		if opts.VLLMMetrics != "" {
			args = append(args, "--vllm-metrics", opts.VLLMMetrics)
		}
		jobs = append(jobs, PaneJob{
			SceneID: id,
			Label:   lbl,
			Title:   fmt.Sprintf("%s · %s", lbl, id),
			Args:    args,
		})
	}
	return jobs
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func buildPaneShellCommand(exe string, job PaneJob, suiteDir string) string {
	var parts []string
	for _, envKey := range []string{"REALISM_BENCH_HOME", "REALISM_BENCH_TASKS_DIR"} {
		if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
			parts = append(parts, envKey+"="+shellQuote(val))
		}
	}
	if suiteDir != "" {
		parts = append(parts, "REALISM_BENCH_SUITE_DIR="+shellQuote(suiteDir))
	}
	parts = append(parts, shellQuote(exe))
	for _, a := range job.Args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// canonicalSceneOrder orders v1.0 scenes as R1, R2, R3, C1, C2 so panes appear in ladder order.
func canonicalSceneOrder(id string) int {
	switch id {
	case "r-rain-window":
		return 0
	case "r-glass-counter":
		return 1
	case "r-wet-lot":
		return 2
	case "dusk-regatta":
		return 3
	case "last-call":
		return 4
	default:
		return 100
	}
}

func detectPaneSpawner(requested string) (string, error) {
	req := strings.ToLower(strings.TrimSpace(requested))
	if req != "" && req != "auto" {
		if req == "tmux" && os.Getenv("TMUX") != "" {
			return "tmux-window", nil
		}
		return req, nil
	}

	if os.Getenv("TMUX") != "" {
		if _, err := exec.LookPath("tmux"); err == nil {
			return "tmux-window", nil
		}
	}
	if os.Getenv("WEZTERM_PANE") != "" {
		if _, err := exec.LookPath("wezterm"); err == nil {
			return "wezterm", nil
		}
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" {
		if _, err := exec.LookPath("kitty"); err == nil {
			return "kitty", nil
		}
	}
	if _, err := exec.LookPath("tmux"); err == nil {
		return "tmux", nil
	}
	if runtime.GOOS == "darwin" {
		if os.Getenv("TERM_PROGRAM") == "iTerm.app" {
			return "iterm", nil
		}
		return "terminal", nil
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		for _, termBin := range []string{"ghostty", "wezterm", "kitty", "gnome-terminal", "konsole", "alacritty", "xterm"} {
			if _, err := exec.LookPath(termBin); err == nil {
				return termBin, nil
			}
		}
	}
	return "", fmt.Errorf("no pane spawner found (install tmux via `brew install tmux` or `apt install tmux` for 5-pane parallel runs, or pass --sequential)")
}

// SpawnParallelPanes launches one independent terminal pane per scene so all 5 agents run
// in parallel with isolated sessions while Chrome GPU evals serialize safely via eval.lock.
func SpawnParallelPanes(opts SuitePaneOpts, jobs []PaneJob) error {
	if len(jobs) == 0 {
		return fmt.Errorf("no scenes to launch")
	}
	spawner, err := detectPaneSpawner(opts.Spawner)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "realism-bench"
	}

	modeLabel := "interactive TUI"
	if opts.Headless {
		modeLabel = "unattended headless"
	}
	fmt.Printf("▶ Spawning %d isolated parallel panes via %s (%s · GPU eval serialized via eval.lock)\n",
		len(jobs), spawner, modeLabel)

	switch spawner {
	case "tmux-window":
		return spawnTmuxPanes(exe, jobs, opts, true)
	case "tmux":
		return spawnTmuxPanes(exe, jobs, opts, false)
	case "wezterm":
		return spawnWeztermPanes(exe, jobs)
	case "kitty":
		return spawnKittyPanes(exe, jobs)
	case "iterm":
		return spawnITermPanes(exe, jobs)
	case "terminal":
		return spawnMacTerminalWindows(exe, jobs)
	case "ghostty", "gnome-terminal", "konsole", "alacritty", "xterm":
		return spawnLinuxGUIWindows(spawner, exe, jobs)
	default:
		return fmt.Errorf("unsupported spawner %q (use auto, tmux, wezterm, kitty, iterm, terminal, or ghostty)", spawner)
	}
}

func sanitizeTmuxName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 20 {
		out = out[:20]
	}
	if out == "" {
		return "suite"
	}
	return out
}

func spawnTmuxPanes(exe string, jobs []PaneJob, opts SuitePaneOpts, insideTmux bool) error {
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		return fmt.Errorf("tmux not found on PATH: %w", err)
	}

	runTmux := func(args ...string) (string, error) {
		out, err := exec.Command(tmuxBin, args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("tmux %s: %v (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}

	suiteDir, _ := os.MkdirTemp("", "rb-suite-*")
	tag := sanitizeTmuxName(opts.Model)
	winName := "rb-" + tag
	sessionName := fmt.Sprintf("rb-%s-%s", tag, time.Now().Format("150405"))

	cols, rows := 220, 60
	if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w >= 80 && h >= 24 {
		cols, rows = w, h
	}

	bashBin, _ := exec.LookPath("bash")
	if bashBin == "" {
		bashBin = "/bin/sh"
	}
	autoClose := "0"
	if opts.Headless && !insideTmux {
		autoClose = "1"
	}
	killTarget := sessionName
	killCmd := fmt.Sprintf("%s kill-session -t %s", shellQuote(tmuxBin), shellQuote(killTarget))
	if insideTmux {
		killCmd = fmt.Sprintf("%s kill-window", shellQuote(tmuxBin))
	}

	wrapPaneCmd := func(job PaneJob) string {
		raw := buildPaneShellCommand(exe, job, suiteDir)
		if bashBin == "/bin/sh" {
			return fmt.Sprintf(`%s; _ec=$?; printf "\n━━━ Done (exit %%d) · Press Enter to close pane · Ctrl-b q to exit all ━━━\n" "$_ec"; read _`, raw)
		}
		inner := fmt.Sprintf(
			`%s; _ec=$?; touch %s; `+
				`if [ %q = "1" ] && [ "$(ls -1 %s/*.done 2>/dev/null | wc -l | tr -d ' ')" -ge %d ]; then `+
				`printf "\n✓ All %d scenes complete! Returning to your shell in 3s…\n"; sleep 3; %s 2>/dev/null || true; exit 0; fi; `+
				`printf "\n━━━ Done (exit %%d) · Press [q] to exit all · [Enter] to close pane ━━━\n" "$_ec"; `+
				`while IFS= read -r -n 1 _k; do case "$_k" in q|Q) %s 2>/dev/null || true; exit 0 ;; "") exit 0 ;; esac; done`,
			raw,
			shellQuote(filepath.Join(suiteDir, job.SceneID+".done")),
			autoClose,
			shellQuote(suiteDir),
			len(jobs),
			len(jobs),
			killCmd,
			killCmd,
		)
		return shellQuote(bashBin) + " -c " + shellQuote(inner)
	}

	firstCmd := wrapPaneCmd(jobs[0])
	var targetWin, firstPane string
	if insideTmux {
		out, err := runTmux("new-window", "-P", "-F", "#{window_id} #{pane_id}", "-n", winName, firstCmd)
		if err != nil {
			return err
		}
		parts := strings.Fields(out)
		if len(parts) < 2 {
			return fmt.Errorf("unexpected tmux new-window output: %q", out)
		}
		targetWin, firstPane = parts[0], parts[1]
	} else {
		out, err := runTmux("new-session", "-d", "-P", "-F", "#{window_id} #{pane_id}",
			"-s", sessionName, "-n", winName,
			"-x", fmt.Sprintf("%d", cols), "-y", fmt.Sprintf("%d", rows),
			firstCmd)
		if err != nil {
			return err
		}
		parts := strings.Fields(out)
		if len(parts) < 2 {
			return fmt.Errorf("unexpected tmux new-session output: %q", out)
		}
		targetWin, firstPane = parts[0], parts[1]
		_, _ = runTmux("set-option", "-t", sessionName, "mouse", "on")
		_, _ = runTmux("set-option", "-t", sessionName, "status-right-length", "100")
		_, _ = runTmux("set-option", "-t", sessionName, "status-right", " #[fg=black,bg=yellow,bold] Done pane: [q] exit all · [Enter] close pane · Anytime: Ctrl-b q exit all · Ctrl-b d detach #[default] ")
		_, _ = runTmux("bind-key", "-T", "prefix", "q", "kill-session")
		_, _ = runTmux("bind-key", "-T", "prefix", "X", "kill-session")
	}

	_, _ = runTmux("set-window-option", "-t", targetWin, "pane-border-status", "top")
	_, _ = runTmux("set-window-option", "-t", targetWin, "pane-border-format", " #[bold]#{pane_title}#[default] ")
	_, _ = runTmux("select-pane", "-t", firstPane, "-T", jobs[0].Title)

	for _, job := range jobs[1:] {
		cmdStr := wrapPaneCmd(job)
		paneID, err := runTmux("split-window", "-t", targetWin, "-P", "-F", "#{pane_id}", cmdStr)
		if err != nil {
			return err
		}
		_, _ = runTmux("select-pane", "-t", paneID, "-T", job.Title)
		_, _ = runTmux("select-layout", "-t", targetWin, "tiled")
	}
	_, _ = runTmux("select-pane", "-t", firstPane)

	if insideTmux {
		fmt.Printf("✓ Opened tmux window %q with %d tiled panes (in finished panes: [q] exit all · [Enter] close pane)\n", winName, len(jobs))
		return nil
	}

	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Printf("✓ Spawned %d tiled panes in tmux session %q\n  Attach with: tmux attach -t %s\n", len(jobs), sessionName, sessionName)
		return nil
	}

	fmt.Printf("✓ Attaching to tmux session %q (%d tiled panes · [q] on done pane or Ctrl-b q to exit all · Ctrl-b d to detach)\n", sessionName, len(jobs))
	att := exec.Command(tmuxBin, "attach-session", "-t", sessionName)
	att.Stdin = os.Stdin
	att.Stdout = os.Stdout
	att.Stderr = os.Stderr
	_ = att.Run()

	// Check if user detached (session still running) vs finished/exited
	if exec.Command(tmuxBin, "has-session", "-t", sessionName).Run() == nil {
		fmt.Printf("\nDetached from tmux session %q (panes still running).\n  Reattach: tmux attach -t %s\n  Stop all: tmux kill-session -t %s\n", sessionName, sessionName, sessionName)
		return nil
	}

	printParallelSuiteSummary(jobs, suiteDir)
	if suiteDir != "" {
		_ = os.RemoveAll(suiteDir)
	}
	return nil
}

func printParallelSuiteSummary(jobs []PaneJob, suiteDir string) {
	if suiteDir == "" {
		return
	}
	var found int
	results := make([]*paneResultSummary, len(jobs))
	for i, j := range jobs {
		raw, err := os.ReadFile(filepath.Join(suiteDir, j.SceneID+".json"))
		if err != nil {
			continue
		}
		var s paneResultSummary
		if json.Unmarshal(raw, &s) == nil {
			results[i] = &s
			found++
		}
	}
	if found == 0 {
		return
	}
	fmt.Println("\n━━━ Realism-Bench v1.0 Parallel Suite Summary ━━━")
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "SCENE\tGATE\tPERF\tWALL\tCLOUD URL")
	for i, j := range jobs {
		r := results[i]
		if r == nil {
			fmt.Fprintf(tw, "%s (%s)\t-\t-\t-\t-\n", j.Label, j.SceneID)
			continue
		}
		gate := "PENDING"
		if r.Error != "" {
			gate = "ERR"
		} else if r.Evaled {
			if r.Passed {
				gate = "PASS"
			} else {
				gate = "FAIL"
			}
		}
		perf := "-"
		if r.AvgFPS > 0 {
			tag := "Offline"
			if r.Realtime {
				tag = "RT ✓"
			}
			perf = fmt.Sprintf("%.1f FPS (%s)", r.AvgFPS, tag)
		}
		wall := "-"
		if r.WallS > 0 {
			wall = fmt.Sprintf("%.0fs", r.WallS)
		}
		url := r.SubmittedURL
		if url == "" {
			url = "-"
		}
		fmt.Fprintf(tw, "%s (%s)\t%s\t%s\t%s\t%s\n", j.Label, j.SceneID, gate, perf, wall, url)
	}
	_ = tw.Flush()
	fmt.Println("")
}

func spawnWeztermPanes(exe string, jobs []PaneJob) error {
	bin, err := exec.LookPath("wezterm")
	if err != nil {
		return err
	}
	var rootPane string
	for i, job := range jobs {
		cmdStr := buildPaneShellCommand(exe, job, "")
		var cmd *exec.Cmd
		if i == 0 {
			cmd = exec.Command(bin, "cli", "spawn", "--", "sh", "-lc", cmdStr)
		} else {
			args := []string{"cli", "split-pane", "--pane-id", rootPane}
			if i%2 == 1 {
				args = append(args, "--right")
			} else {
				args = append(args, "--bottom")
			}
			args = append(args, "--", "sh", "-lc", cmdStr)
			cmd = exec.Command(bin, args...)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("wezterm spawn %s: %v (%s)", job.SceneID, err, strings.TrimSpace(string(out)))
		}
		if i == 0 {
			rootPane = strings.TrimSpace(string(out))
		}
	}
	fmt.Printf("✓ Spawned %d parallel WezTerm panes\n", len(jobs))
	return nil
}

func spawnKittyPanes(exe string, jobs []PaneJob) error {
	bin, err := exec.LookPath("kitty")
	if err != nil {
		return err
	}
	for i, job := range jobs {
		cmdStr := buildPaneShellCommand(exe, job, "")
		launchType := "window"
		if i == 0 {
			launchType = "tab"
		}
		out, err := exec.Command(bin, "@", "launch", "--type="+launchType, "--title", job.Title, "--keep-focus", "sh", "-lc", cmdStr).CombinedOutput()
		if err != nil {
			return fmt.Errorf("kitty launch %s: %v (%s)", job.SceneID, err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Printf("✓ Spawned %d parallel Kitty panes\n", len(jobs))
	return nil
}

func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func spawnITermPanes(exe string, jobs []PaneJob) error {
	var script strings.Builder
	script.WriteString("tell application \"iTerm\"\n")
	script.WriteString("  activate\n")
	script.WriteString("  set newWin to (create window with default profile)\n")
	script.WriteString("  tell current session of newWin\n")
	script.WriteString(fmt.Sprintf("    set name to \"%s\"\n", escapeAppleScript(jobs[0].Title)))
	script.WriteString(fmt.Sprintf("    write text \"%s\"\n", escapeAppleScript(buildPaneShellCommand(exe, jobs[0], ""))))
	for i, job := range jobs[1:] {
		dir := "vertically"
		if i%2 == 1 {
			dir = "horizontally"
		}
		script.WriteString(fmt.Sprintf("    set p%d to (split %s with default profile)\n", i, dir))
		script.WriteString(fmt.Sprintf("    tell p%d\n", i))
		script.WriteString(fmt.Sprintf("      set name to \"%s\"\n", escapeAppleScript(job.Title)))
		script.WriteString(fmt.Sprintf("      write text \"%s\"\n", escapeAppleScript(buildPaneShellCommand(exe, job, ""))))
		script.WriteString("    end tell\n")
	}
	script.WriteString("  end tell\n")
	script.WriteString("end tell\n")

	out, err := exec.Command("osascript", "-e", script.String()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("iTerm2 AppleScript failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	fmt.Printf("✓ Opened iTerm2 window with %d parallel panes\n", len(jobs))
	return nil
}

func spawnMacTerminalWindows(exe string, jobs []PaneJob) error {
	for _, job := range jobs {
		cmdStr := buildPaneShellCommand(exe, job, "")
		as := fmt.Sprintf(`tell application "Terminal"
  activate
  do script "%s"
end tell`, escapeAppleScript(cmdStr))
		if out, err := exec.Command("osascript", "-e", as).CombinedOutput(); err != nil {
			return fmt.Errorf("Terminal.app spawn %s: %v (%s)", job.SceneID, err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Printf("✓ Opened %d macOS Terminal windows\n", len(jobs))
	return nil
}

func spawnLinuxGUIWindows(termBin, exe string, jobs []PaneJob) error {
	bin, err := exec.LookPath(termBin)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		cmdStr := buildPaneShellCommand(exe, job, "") + "; echo ''; read -p 'Press Enter to close...' _"
		var cmd *exec.Cmd
		switch termBin {
		case "ghostty":
			cmd = exec.Command(bin, "-e", "sh", "-lc", cmdStr)
		case "gnome-terminal":
			cmd = exec.Command(bin, "--title="+job.Title, "--", "sh", "-lc", cmdStr)
		case "konsole":
			cmd = exec.Command(bin, "-e", "sh", "-lc", cmdStr)
		case "wezterm":
			cmd = exec.Command(bin, "start", "--", "sh", "-lc", cmdStr)
		case "kitty":
			cmd = exec.Command(bin, "--title", job.Title, "sh", "-lc", cmdStr)
		default:
			cmd = exec.Command(bin, "-e", "sh", "-lc", cmdStr)
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("launch %s for %s: %w", termBin, job.SceneID, err)
		}
	}
	fmt.Printf("✓ Launched %d parallel %s windows\n", len(jobs), termBin)
	return nil
}
