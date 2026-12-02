package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/huh/spinner"
	"github.com/charmbracelet/lipgloss"

	"automagik.si/lmark/internal/client"
	"automagik.si/lmark/internal/config"
	"automagik.si/lmark/internal/eval"
	"automagik.si/lmark/internal/harness"
	"automagik.si/lmark/internal/judge"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/runstore"
	"automagik.si/lmark/internal/tasks"
)

var (
	styleBrand = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0B1120")).
			Background(lipgloss.Color("#F59E0B")).
			Padding(0, 1)

	styleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#F8FAFC"))

	styleMuted = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#94A3B8"))

	styleAccent = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#38BDF8"))

	stylePass = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#052E16")).
			Background(lipgloss.Color("#4ADE80")).
			Padding(0, 1)

	styleFail = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#450A0A")).
			Background(lipgloss.Color("#F87171")).
			Padding(0, 1)

	styleCard = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#334155")).
			Padding(0, 2).
			MarginTop(1).
			MarginBottom(1)

	styleHeaderCard = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#F59E0B")).
			Padding(0, 2).
			MarginTop(1).
			MarginBottom(1)
)

func lmarkTheme() *huh.Theme {
	t := huh.ThemeCharm()
	amber := lipgloss.Color("#F59E0B")
	cyan := lipgloss.Color("#38BDF8")
	slate := lipgloss.Color("#94A3B8")
	white := lipgloss.Color("#F8FAFC")

	t.Focused.Base = t.Focused.Base.BorderForeground(amber)
	t.Focused.Title = t.Focused.Title.Foreground(amber).Bold(true)
	t.Focused.Description = t.Focused.Description.Foreground(slate)
	t.Focused.SelectSelector = lipgloss.NewStyle().Foreground(amber).Bold(true).SetString("▸ ")
	t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(white).Bold(true)
	t.Focused.UnselectedOption = t.Focused.UnselectedOption.Foreground(slate)
	t.Focused.TextInput.Cursor = t.Focused.TextInput.Cursor.Foreground(cyan)
	t.Focused.TextInput.Prompt = t.Focused.TextInput.Prompt.Foreground(amber)
	t.Focused.FocusedButton = t.Focused.FocusedButton.Background(amber).Foreground(lipgloss.Color("#0B1120")).Bold(true)
	return t
}

func lmarkKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Quit = key.NewBinding(
		key.WithKeys("ctrl+c", "esc"),
		key.WithHelp("esc/ctrl+c", "quit"),
	)
	return km
}

func runForm(ctx context.Context, groups ...*huh.Group) error {
	return huh.NewForm(groups...).
		WithTheme(lmarkTheme()).
		WithKeyMap(lmarkKeyMap()).
		RunWithContext(ctx)
}

func renderBanner() {
	line1 := styleBrand.Render("LMARK") + "  " + styleTitle.Render("Universal AI Coding Agent Benchmark")
	line2 := styleMuted.Render("↑/↓ navigate · / filter · enter select · esc / ctrl+c cancel")
	fmt.Println(styleHeaderCard.Render(line1 + "\n" + line2))
}

func runWizard(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}

	renderBanner()

	// 1. Pick benchmark task
	taskList, _ := tasks.List()
	taskOpts := make([]huh.Option[string], 0, len(taskList)+1)
	for _, t := range taskList {
		summary := t.Summary
		if len(summary) > 64 {
			summary = summary[:61] + "..."
		}
		label := fmt.Sprintf("%-14s  %s", t.ID, styleMuted.Render(summary))
		taskOpts = append(taskOpts, huh.NewOption(label, t.ID))
	}
	taskOpts = append(taskOpts, huh.NewOption(fmt.Sprintf("%-14s  %s", "custom", styleMuted.Render("Load your own PROMPT.md file")), "__custom__"))

	selectedTaskID := ""
	if len(taskList) > 0 {
		selectedTaskID = taskList[0].ID
	}

	// 2. Detect installed harnesses
	detected := harness.Detect()
	harnessOpts := make([]huh.Option[string], 0, len(detected)+2)
	defaultHarness := ""
	for _, h := range detected {
		if h.Installed {
			if defaultHarness == "" {
				defaultHarness = h.ID
			}
			meta := h.Path
			if h.Version != "" {
				meta = h.Version
			}
			label := fmt.Sprintf("%-10s  %s", h.ID, styleMuted.Render(meta))
			harnessOpts = append(harnessOpts, huh.NewOption(label, h.ID))
		}
	}
	harnessOpts = append(harnessOpts,
		huh.NewOption(fmt.Sprintf("%-10s  %s", "custom", styleMuted.Render("Run any CLI command template")), "custom"),
		huh.NewOption(fmt.Sprintf("%-10s  %s", "manual", styleMuted.Render("Create workspace and work in your IDE")), "manual"),
	)
	if cfg.DefaultHarness != "" {
		for _, o := range harnessOpts {
			if o.Value == cfg.DefaultHarness {
				defaultHarness = cfg.DefaultHarness
				break
			}
		}
	}
	if defaultHarness == "" {
		defaultHarness = "custom"
	}
	selectedHarness := defaultHarness

	if err := runForm(ctx,
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Choose a benchmark task").
				Options(taskOpts...).
				Value(&selectedTaskID),
		),
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Choose an agent harness").
				Description("Auto-detected coding agents on your PATH").
				Options(harnessOpts...).
				Value(&selectedHarness),
		),
	); err != nil {
		return err
	}

	// Resolve task (prompt for file if custom)
	var chosenTask tasks.Task
	if selectedTaskID == "__custom__" {
		var promptPath string
		if err := runForm(ctx, huh.NewGroup(
			huh.NewInput().
				Title("Path to PROMPT.md").
				Placeholder("./my-task/PROMPT.md").
				Value(&promptPath),
		)); err != nil {
			return err
		}
		chosenTask, err = tasks.Load(strings.TrimSpace(promptPath))
		if err != nil {
			return err
		}
	} else {
		chosenTask, err = tasks.Load(selectedTaskID)
		if err != nil {
			return err
		}
	}

	// If custom harness, ask for command template
	var customCmd string
	if selectedHarness == "custom" {
		if err := runForm(ctx, huh.NewGroup(
			huh.NewInput().
				Title("Custom command template").
				Description("Use {prompt} or {prompt_file} as placeholders").
				Placeholder("my-agent --prompt {prompt}").
				Value(&customCmd),
		)); err != nil {
			return err
		}
	}

	// 3. Pick model & reasoning effort (dropdown pickers for both!)
	var model string
	var effort string
	if selectedHarness != "manual" {
		var liveModels []harness.ModelOption
		if selectedHarness == "agy" {
			_ = spinner.New().
				Title("Fetching available models from agy…").
				Context(ctx).
				Action(func() {
					liveModels = harness.DetectModels(ctx, selectedHarness)
				}).
				Run()
			if ctx.Err() != nil {
				return ctx.Err()
			}
		} else {
			liveModels = harness.DetectModels(ctx, selectedHarness)
		}

		modelOpts := make([]huh.Option[string], 0, len(liveModels)+2)
		modelOpts = append(modelOpts, huh.NewOption("Harness default", ""))
		for _, m := range liveModels {
			modelOpts = append(modelOpts, huh.NewOption(m.Label, m.ID))
		}
		modelOpts = append(modelOpts, huh.NewOption("Custom model ID…", "__custom_model__"))

		pick := cfg.DefaultModel
		matched := false
		for _, o := range modelOpts {
			if o.Value == pick {
				matched = true
				break
			}
		}
		if !matched {
			pick = ""
		}

		effortOpts := []huh.Option[string]{
			huh.NewOption("Default (harness / model default)", ""),
			huh.NewOption("low", "low"),
			huh.NewOption("medium", "medium"),
			huh.NewOption("high", "high"),
			huh.NewOption("xhigh", "xhigh"),
			huh.NewOption("max", "max"),
		}

		modelHeight := len(modelOpts) + 2
		if modelHeight > 12 {
			modelHeight = 12
		}

		if err := runForm(ctx,
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Choose a model").
					Description("↑/↓ navigate · / to filter").
					Height(modelHeight).
					Options(modelOpts...).
					Value(&pick),
			),
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Reasoning effort").
					Description("↑/↓ navigate · Enter to select").
					Options(effortOpts...).
					Value(&effort),
			),
		); err != nil {
			return err
		}
		if pick == "__custom_model__" {
			if err := runForm(ctx, huh.NewGroup(
				huh.NewInput().
					Title("Model ID").
					Placeholder("e.g. gemini-4-neon-high").
					Value(&model),
			)); err != nil {
				return err
			}
		} else {
			model = pick
		}
	}
	model = strings.TrimSpace(model)
	effort = strings.TrimSpace(effort)

	cfg.DefaultHarness = selectedHarness
	if model != "" {
		cfg.DefaultModel = model
	}
	_ = config.Save(cfg)

	displayModel := model
	if displayModel == "" {
		displayModel = "default"
	}
	displayEffort := effort
	if displayEffort == "" {
		displayEffort = "default"
	}
	summaryLines := []string{
		fmt.Sprintf("%s  %s", styleMuted.Render("Task     "), styleTitle.Render(chosenTask.ID)),
		fmt.Sprintf("%s  %s", styleMuted.Render("Harness  "), styleAccent.Render(selectedHarness)),
		fmt.Sprintf("%s  %s", styleMuted.Render("Model    "), styleTitle.Render(displayModel)),
		fmt.Sprintf("%s  %s", styleMuted.Render("Effort   "), styleTitle.Render(displayEffort)),
		fmt.Sprintf("%s  %s", styleMuted.Render("Workspace"), styleMuted.Render(fmt.Sprintf("~/.lmark/runs/%s/.../workspace", chosenTask.ID))),
	}
	fmt.Println(styleCard.Render(strings.Join(summaryLines, "\n")))

	// Execute agent inside live PTY HUD
	bundle, err := runner.Execute(ctx, store, runner.RunRequest{
		Task:      chosenTask,
		User:      cfg.User,
		Harness:   selectedHarness,
		Model:     model,
		Effort:    effort,
		CustomCmd: strings.TrimSpace(customCmd),
	})
	if err != nil {
		return err
	}

	// 4. Automatic evaluation + full showcase video capture
	evalCtx, evalCancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	var ev runstore.EvalReport
	var evErr error
	_ = spinner.New().
		Title("Evaluating build, tests, Chrome CDP & recording showcase.mp4…").
		Context(evalCtx).
		Action(func() {
			ev, evErr = eval.Run(evalCtx, store, bundle.Meta.ID, eval.Options{})
		}).
		Run()
	evalCancel()
	if evalCtx.Err() != nil {
		return evalCtx.Err()
	}

	if evErr != nil {
		fmt.Printf("\n%s  Eval error: %v\n", styleFail.Render("WARN"), evErr)
	} else {
		bundle.Eval = &ev
		renderEvalCard(bundle.Meta, ev)
	}

	// 5. Post-run action menu (arrow keys, no y/N boilerplate)
	for {
		action := "view"
		if err := runForm(ctx, huh.NewGroup(
			huh.NewSelect[string]().
				Title("What next?").
				Options(
					huh.NewOption("Open Leaderboard & Blind Video Arena  (lmark view)", "view"),
					huh.NewOption("Run independent agent judge           (lmark judge)", "judge"),
					huh.NewOption(fmt.Sprintf("Submit run + video to cloud           (%s)", cfg.CloudURL), "submit"),
					huh.NewOption("Done (exit)", "done"),
				).
				Value(&action),
		)); err != nil {
			return err
		}

		switch action {
		case "view":
			srvCtx, srvCancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
			defer srvCancel()
			return cmdServe(srvCtx, nil, true)
		case "judge":
			jh, jerr := pickJudgeHarnessInteractive(ctx)
			if jerr != nil {
				if jerr == huh.ErrUserAborted {
					continue
				}
				fmt.Printf("%s  %v\n", styleFail.Render("WARN"), jerr)
				continue
			}
			var jm string
			_ = runForm(ctx, huh.NewGroup(
				huh.NewInput().
					Title("Judge model").
					Description("Leave blank for harness default").
					Placeholder("default").
					Value(&jm),
			))
			jr, err := judge.Run(ctx, store, judge.Request{
				RunID:        bundle.Meta.ID,
				JudgeHarness: jh,
				JudgeModel:   strings.TrimSpace(jm),
				Yolo:         true,
			})
			if err != nil {
				fmt.Printf("%s  Judge error: %v\n", styleFail.Render("WARN"), err)
			} else {
				bundle.Judge = &jr
				fmt.Println(styleCard.Render(fmt.Sprintf("%s  Judge score: %s\n%s",
					stylePass.Render("JUDGED"),
					styleTitle.Render(fmt.Sprintf("%.1f / 100", jr.Overall)),
					styleMuted.Render(jr.Summary))))
			}
		case "submit":
			var subRes client.SubmitResult
			var subErr error
			_ = spinner.New().
				Title(fmt.Sprintf("Uploading run + showcase video to %s…", cfg.CloudURL)).
				Context(ctx).
				Action(func() {
					subRes, subErr = client.Submit(cfg.CloudURL, cfg.CloudToken, bundle)
				}).
				Run()
			if subErr != nil {
				fmt.Printf("%s  Submit failed: %v\n", styleFail.Render("FAIL"), subErr)
			} else {
				fmt.Println(styleCard.Render(fmt.Sprintf("%s  Submitted to cloud\n%s",
					stylePass.Render("LIVE"),
					styleAccent.Render(subRes.URL))))
			}
		case "done":
			return nil
		}
	}
}

func renderEvalCard(meta runstore.RunMeta, ev runstore.EvalReport) {
	badge := styleFail.Render("FAIL")
	if ev.Passed {
		badge = stylePass.Render("PASS")
	}
	lines := []string{
		fmt.Sprintf("%s  %s  %s", badge, styleTitle.Render(meta.ID), styleMuted.Render(fmt.Sprintf("(%.1fs · %d files · %d LOC)", meta.WallSeconds, meta.FilesChanged, meta.SourceLOC))),
		fmt.Sprintf("  Build %d · Tests %d pass/%d fail · HTTP %d · Non-blank %.1f%% · Console err %d",
			ev.BuildExit, ev.TestsPassed, ev.TestsFailed, ev.HTTPStatus, ev.NonBlankRatio*100, len(ev.ConsoleErrors)),
	}
	if ev.AvgFPS > 0 {
		lines = append(lines, fmt.Sprintf("  Perf  %s  (p95 %.1f ms/frame)", styleAccent.Render(fmt.Sprintf("%.1f FPS", ev.AvgFPS)), ev.P95FrameMs))
	}
	if ev.VideoFile != "" {
		lines = append(lines, fmt.Sprintf("  Video %s", styleTitle.Render(ev.VideoFile)))
	}
	if ev.FailureReason != "" {
		lines = append(lines, styleMuted.Render("  Reason: "+ev.FailureReason))
	}
	fmt.Println(styleCard.Render(strings.Join(lines, "\n")))
}

func pickJudgeHarnessInteractive(ctx context.Context) (string, error) {
	detected := harness.Detect()
	var opts []huh.Option[string]
	var selected string
	for _, h := range detected {
		if h.Installed {
			if selected == "" {
				selected = h.ID
			}
			meta := h.Path
			if h.Version != "" {
				meta = h.Version
			}
			opts = append(opts, huh.NewOption(fmt.Sprintf("%-10s  %s", h.ID, styleMuted.Render(meta)), h.ID))
		}
	}
	if len(opts) == 0 {
		return "", fmt.Errorf("no agent harness found on PATH for judge; pass --cmd")
	}
	if err := runForm(ctx, huh.NewGroup(
		huh.NewSelect[string]().
			Title("Choose judge agent harness").
			Options(opts...).
			Value(&selected),
	)); err != nil {
		return "", err
	}
	return selected, nil
}
