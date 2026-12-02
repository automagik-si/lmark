// Package harness detects installed coding-agent CLIs and builds interactive launch commands.
package harness

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type Info struct {
	ID          string
	Name        string
	Binary      string
	Path        string
	Version     string
	Installed   bool
	Description string
}

type LaunchOpts struct {
	Harness    string
	Model      string
	Effort     string
	Yolo       bool
	Prompt     string
	PromptFile string
	CustomCmd  string // e.g. "my-agent --prompt {prompt}"
}

var known = []Info{
	{ID: "agy", Name: "Antigravity CLI (agy)", Binary: "agy", Description: "Interactive Antigravity CLI (--prompt-interactive)"},
	{ID: "claude", Name: "Claude Code (claude)", Binary: "claude", Description: "Interactive Claude Code CLI"},
	{ID: "codex", Name: "Codex CLI (codex)", Binary: "codex", Description: "Interactive OpenAI Codex CLI"},
	{ID: "omp", Name: "Oh-My-Pi (omp)", Binary: "omp", Description: "Interactive omp terminal coding agent"},
	{ID: "dsh", Name: "Automagik / DSH (dsh)", Binary: "dsh", Description: "Automagik DSH terminal UI"},
	{ID: "gemini", Name: "Gemini CLI (gemini)", Binary: "gemini", Description: "Interactive Gemini CLI"},
}

// Detect returns all known harnesses with installation status and resolved binary path.
func Detect() []Info {
	out := make([]Info, len(known))
	var wg sync.WaitGroup
	for i, k := range known {
		out[i] = k
		if p, err := exec.LookPath(k.Binary); err == nil {
			out[i].Path = p
			out[i].Installed = true
			wg.Add(1)
			go func(idx int, bin string) {
				defer wg.Done()
				out[idx].Version = probeVersion(bin)
			}(i, p)
		}
	}
	wg.Wait()
	return out
}

func Lookup(id string) (Info, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, k := range Detect() {
		if k.ID == id {
			return k, true
		}
	}
	return Info{}, false
}

type ModelOption struct {
	ID    string
	Label string
}

// DetectModels queries supported harnesses (e.g. `agy models`) or returns curated presets
// so the interactive wizard always offers a dropdown picker (plus custom entry).
func DetectModels(ctx context.Context, harnessID string) []ModelOption {
	h := strings.ToLower(strings.TrimSpace(harnessID))
	switch h {
	case "agy":
		bin, err := exec.LookPath("agy")
		if err != nil {
			return nil
		}
		tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(tctx, bin, "models").CombinedOutput()
		if err != nil {
			return nil
		}
		var models []ModelOption
		for _, rawLine := range strings.Split(string(out), "\n") {
			// Strip any carriage-return spinner prefix on the line.
			if idx := strings.LastIndex(rawLine, "\r"); idx >= 0 {
				rawLine = rawLine[idx+1:]
			}
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.Contains(strings.ToLower(line), "fetching available models") {
				continue
			}
			var id, name string
			if strings.Contains(line, "\t") {
				parts := strings.SplitN(line, "\t", 2)
				id = strings.TrimSpace(parts[0])
				name = strings.TrimSpace(parts[1])
			} else if fields := strings.Fields(line); len(fields) >= 2 {
				id = fields[0]
				name = strings.TrimSpace(strings.TrimPrefix(line, id))
			} else {
				id = line
			}
			if id == "" || strings.Contains(id, " ") {
				continue
			}
			label := id
			if name != "" {
				label = fmt.Sprintf("%-28s  %s", name, id)
			}
			models = append(models, ModelOption{ID: id, Label: label})
		}
		return models
	case "claude":
		return []ModelOption{
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5"},
		}
	case "codex":
		return []ModelOption{
			{ID: "gpt-5.4", Label: "GPT-5.4"},
			{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex"},
			{ID: "o3", Label: "o3"},
		}
	case "gemini":
		return []ModelOption{
			{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash"},
		}
	case "omp", "dsh":
		return []ModelOption{
			{ID: "inkling-2-mini-prime", Label: "Inkling 2 Mini Prime"},
			{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"},
		}
	default:
		return nil
	}
}

func probeVersion(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(string(out)), "\n")[0])
	if len(line) > 64 {
		line = line[:64]
	}
	return line
}

// BuildCommand returns argv (binary + args) to launch the chosen harness interactively.
// For "manual", returns nil argv (caller waits for user to finish in their IDE).
func BuildCommand(opts LaunchOpts) ([]string, error) {
	h := strings.ToLower(strings.TrimSpace(opts.Harness))
	if h == "manual" {
		return nil, nil
	}
	if h == "custom" || strings.TrimSpace(opts.CustomCmd) != "" {
		tpl := strings.TrimSpace(opts.CustomCmd)
		if tpl == "" {
			return nil, fmt.Errorf("custom harness requires --cmd")
		}
		// Pass prompt via env LMARK_PROMPT / LMARK_PROMPT_FILE and substitute placeholders cleanly.
		tpl = strings.ReplaceAll(tpl, "{prompt_file}", opts.PromptFile)
		tpl = strings.ReplaceAll(tpl, "{prompt}", "$LMARK_PROMPT")
		return []string{"sh", "-c", tpl}, nil
	}

	switch h {
	case "agy":
		args := []string{"agy"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Effort != "" {
			args = append(args, "--effort", opts.Effort)
		}
		if opts.Yolo {
			args = append(args, "--dangerously-skip-permissions")
		}
		if opts.Prompt != "" {
			args = append(args, "-i", opts.Prompt)
		}
		return args, nil

	case "claude":
		args := []string{"claude"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Effort != "" {
			args = append(args, "--effort", opts.Effort)
		}
		if opts.Yolo {
			args = append(args, "--dangerously-skip-permissions")
		}
		if opts.Prompt != "" {
			args = append(args, opts.Prompt)
		}
		return args, nil

	case "codex":
		args := []string{"codex"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Effort != "" {
			args = append(args, "-c", "model_reasoning_effort="+opts.Effort)
		}
		if opts.Yolo {
			args = append(args, "--dangerously-bypass-approvals-and-sandbox")
		}
		if opts.Prompt != "" {
			args = append(args, opts.Prompt)
		}
		return args, nil

	case "omp":
		args := []string{"omp"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Effort != "" {
			args = append(args, "--thinking", opts.Effort)
		}
		if opts.Yolo {
			args = append(args, "--auto-approve", "--approval-mode", "yolo")
		}
		if opts.Prompt != "" {
			args = append(args, opts.Prompt)
		}
		return args, nil

	case "dsh":
		return []string{"dsh", "tui"}, nil

	case "gemini":
		args := []string{"gemini"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Yolo {
			args = append(args, "--yolo")
		}
		if opts.Prompt != "" {
			args = append(args, "-i", opts.Prompt)
		}
		return args, nil

	default:
		// Treat unknown harness ID as a direct binary name on PATH
		if _, err := exec.LookPath(h); err != nil {
			return nil, fmt.Errorf("unknown harness %q (not found on PATH)", opts.Harness)
		}
		args := []string{h}
		if opts.Prompt != "" {
			args = append(args, opts.Prompt)
		}
		return args, nil
	}
}
