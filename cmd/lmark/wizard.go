package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"automagik.si/lmark/internal/client"
	"automagik.si/lmark/internal/config"
	"automagik.si/lmark/internal/eval"
	"automagik.si/lmark/internal/harness"
	"automagik.si/lmark/internal/judge"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/runstore"
	"automagik.si/lmark/internal/tasks"
)

func runWizard(ctx context.Context) error {
	in := bufio.NewReader(os.Stdin)
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}

	fmt.Println("\n┌───────────────────────────────────────────────┐")
	fmt.Println("│  lmark — universal AI coding agent benchmark  │")
	fmt.Println("└───────────────────────────────────────────────┘")

	// 1. Pick task
	taskList, _ := tasks.List()
	fmt.Println("\n1) Choose a benchmark task:")
	for i, t := range taskList {
		fmt.Printf("   [%d] %-16s  %s\n", i+1, t.ID, t.Summary)
	}
	customIdx := len(taskList) + 1
	fmt.Printf("   [%d] %-16s  Load a custom PROMPT.md file\n", customIdx, "custom")

	choice := promptInt(in, fmt.Sprintf("   Select [1-%d] (default 1): ", customIdx), 1, 1, customIdx)
	var chosenTask tasks.Task
	if choice == customIdx {
		p := promptStr(in, "   Path to PROMPT.md: ", "")
		chosenTask, err = tasks.Load(p)
		if err != nil {
			return err
		}
	} else {
		chosenTask = taskList[choice-1]
	}

	// 2. Pick harness (auto-detected on PATH)
	detected := harness.Detect()
	fmt.Println("\n2) Choose an agent harness:")
	var options []struct {
		id    string
		label string
	}
	for _, h := range detected {
		if h.Installed {
			ver := ""
			if h.Version != "" {
				ver = " · " + h.Version
			}
			options = append(options, struct{ id, label string }{h.ID, fmt.Sprintf("%-8s (%s%s)", h.ID, h.Path, ver)})
		}
	}
	options = append(options,
		struct{ id, label string }{"custom", "custom   (run any CLI command template)"},
		struct{ id, label string }{"manual", "manual   (create workspace & run in your IDE)"},
	)
	for i, o := range options {
		fmt.Printf("   [%d] %s\n", i+1, o.label)
	}
	hChoice := promptInt(in, fmt.Sprintf("   Select [1-%d] (default 1): ", len(options)), 1, 1, len(options))
	chosenHarness := options[hChoice-1].id

	var customCmd string
	if chosenHarness == "custom" {
		customCmd = promptStr(in, "   Command template (use {prompt} or {prompt_file}): ", "")
	}

	// 3. Model, effort, user handle, autonomous flag
	fmt.Println("\n3) System & attribution (shown transparently on the leaderboard):")
	userHandle := promptStr(in, fmt.Sprintf("   Your handle [%s]: ", cfg.User), cfg.User)
	model := promptStr(in, "   Model name (e.g. neon, opus, inkling-2-mini-prime) [default]: ", "")
	effort := promptStr(in, "   Reasoning effort (low/medium/high/xhigh, Enter to skip): ", "")
	yolo := promptYesNo(in, "   Autonomous mode (skip tool permission prompts)? [y/N]: ", false)

	cfg.User = userHandle
	cfg.DefaultHarness = chosenHarness
	if model != "" {
		cfg.DefaultModel = model
	}
	_ = config.Save(cfg)

	fmt.Printf("\n▶ Launching %s in ~/.lmark/runs/%s/.../workspace\n", chosenHarness, chosenTask.ID)
	bundle, err := runner.Execute(ctx, store, runner.RunRequest{
		Task:      chosenTask,
		User:      userHandle,
		Harness:   chosenHarness,
		Model:     model,
		Effort:    effort,
		Yolo:      yolo,
		CustomCmd: customCmd,
	})
	if err != nil {
		return err
	}
	fmt.Printf("\n✓ Finished %s in %.1fs (%d files, %d LOC)\n",
		bundle.Meta.ID, bundle.Meta.WallSeconds, bundle.Meta.FilesChanged, bundle.Meta.SourceLOC)

	// 4. Automatic post-run eval + showcase.mp4
	fmt.Println("\n▶ Running automatic evaluation + full showcase video capture...")
	ev, err := eval.Run(ctx, store, bundle.Meta.ID, eval.Options{})
	if err != nil {
		fmt.Printf("  Eval warning: %v\n", err)
	} else {
		printEvalSummary(ev)
		bundle.Eval = &ev
	}

	// 5. Optional judge harness
	if promptYesNo(in, "\nRun another agent harness as independent judge now? [y/N]: ", false) {
		jh, jerr := pickJudgeHarnessInteractive()
		if jerr == nil {
			jm := promptStr(in, "   Judge model (Enter for harness default): ", "")
			jr, err := judge.Run(ctx, store, judge.Request{
				RunID:        bundle.Meta.ID,
				JudgeHarness: jh,
				JudgeModel:   jm,
				Yolo:         true,
			})
			if err != nil {
				fmt.Printf("  Judge warning: %v\n", err)
			} else {
				fmt.Printf("✓ Judge score: %.1f/100 — %s\n", jr.Overall, jr.Summary)
				bundle.Judge = &jr
			}
		}
	}

	// 6. Optional cloud submission
	if promptYesNo(in, fmt.Sprintf("\nSubmit results + video to cloud (%s)? [y/N]: ", cfg.CloudURL), false) {
		res, err := client.Submit(cfg.CloudURL, cfg.CloudToken, bundle)
		if err != nil {
			fmt.Printf("  Submit warning: %v\n", err)
		} else {
			fmt.Printf("✓ Submitted to cloud: %s\n", res.URL)
		}
	}

	fmt.Println("\nNext: run `lmark view` to browse the leaderboard & vote in the Blind Video Arena.")
	return nil
}

func pickJudgeHarnessInteractive() (string, error) {
	in := bufio.NewReader(os.Stdin)
	detected := harness.Detect()
	var installed []harness.Info
	for _, h := range detected {
		if h.Installed {
			installed = append(installed, h)
		}
	}
	if len(installed) == 0 {
		return "", fmt.Errorf("no agent harness found on PATH for judge; pass --cmd")
	}
	fmt.Println("\nChoose judge agent harness:")
	for i, h := range installed {
		fmt.Printf("   [%d] %-8s (%s)\n", i+1, h.ID, h.Path)
	}
	idx := promptInt(in, fmt.Sprintf("   Select [1-%d] (default 1): ", len(installed)), 1, 1, len(installed))
	return installed[idx-1].ID, nil
}

func promptStr(in *bufio.Reader, label, def string) string {
	fmt.Print(label)
	line, _ := in.ReadString('\n')
	v := strings.TrimSpace(line)
	if v == "" {
		return def
	}
	return v
}

func promptInt(in *bufio.Reader, label string, def, minV, maxV int) int {
	for {
		fmt.Print(label)
		line, _ := in.ReadString('\n')
		v := strings.TrimSpace(line)
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err == nil && n >= minV && n <= maxV {
			return n
		}
		fmt.Printf("   Please enter a number between %d and %d.\n", minV, maxV)
	}
}

func promptYesNo(in *bufio.Reader, label string, def bool) bool {
	fmt.Print(label)
	line, _ := in.ReadString('\n')
	v := strings.ToLower(strings.TrimSpace(line))
	if v == "" {
		return def
	}
	return v == "y" || v == "yes" || v == "s" || v == "sim"
}
