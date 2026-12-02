// Package harness detects installed coding-agent CLIs and builds interactive launch commands.
package harness

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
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
	out := make([]Info, 0, len(known))
	for _, k := range known {
		item := k
		if p, err := exec.LookPath(k.Binary); err == nil {
			item.Path = p
			item.Installed = true
			item.Version = probeVersion(p)
		}
		out = append(out, item)
	}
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

func probeVersion(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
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
