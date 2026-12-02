// Command lmark is a lightweight, universal benchmark CLI for AI coding agents across any model and harness.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"

	"automagik.si/lmark/internal/client"
	"automagik.si/lmark/internal/config"
	"automagik.si/lmark/internal/eval"
	"automagik.si/lmark/internal/judge"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/runstore"
	"automagik.si/lmark/internal/server"
	"automagik.si/lmark/internal/tasks"
	"automagik.si/lmark/web"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if len(os.Args) < 2 {
		if err := runWizard(ctx); err != nil {
			fatalf("%v", err)
		}
		return
	}

	switch os.Args[1] {
	case "-h", "--help", "help":
		printUsage()
	case "run":
		if err := cmdRun(ctx, os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
	case "eval":
		if err := cmdEval(ctx, os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
	case "judge":
		if err := cmdJudge(ctx, os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
	case "view":
		if err := cmdServe(ctx, os.Args[2:], true); err != nil {
			fatalf("%v", err)
		}
	case "serve":
		if err := cmdServe(ctx, os.Args[2:], false); err != nil {
			fatalf("%v", err)
		}
	case "submit":
		if err := cmdSubmit(os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
	case "list", "ls":
		if err := cmdList(os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
	case "login", "config":
		if err := cmdLogin(os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
	default:
		fmt.Fprintf(os.Stderr, "lmark: unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Print(`lmark — universal benchmark CLI for AI coding agents

Usage:
  lmark                                 interactive wizard (pick task, harness, model & run live)
  lmark run <task> [flags]              run a benchmark in ~/.lmark/runs/ and auto-evaluate
  lmark eval <run-id> [flags]           build, test, inspect via Chrome CDP & record showcase.mp4
  lmark judge <run-id> [flags]          launch another agent harness as independent judge -> judge.json
  lmark view [--addr 127.0.0.1:4173]    open the local leaderboard & blind video arena web UI
  lmark submit <run-id> [--cloud URL]   upload evaluated run + showcase video to a cloud ranking server
  lmark serve [--addr :8080] [--token]  host the public/private cloud leaderboard & blind video arena
  lmark list [--task <id>]              list runs in ~/.lmark/runs/
  lmark login [--user H] [--cloud URL]  save your handle and cloud submission endpoint
`)
}

func cmdRun(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	var (
		harnessID  = fs.String("harness", "", "agent harness (agy, claude, codex, omp, dsh, custom, manual)")
		model      = fs.String("model", "", "model identifier (e.g. neon, inkling-2-mini-prime, opus)")
		effort     = fs.String("effort", "", "reasoning effort (e.g. high, xhigh)")
		userHandle = fs.String("user", "", "user handle for leaderboard attribution")
		customCmd  = fs.String("cmd", "", "custom command template ({prompt} or {prompt_file})")
		yolo       = fs.Bool("yolo", false, "pass auto-approve / skip-permissions flag to harness")
		noHUD      = fs.Bool("no-hud", false, "disable live PTY status bar")
		noEval     = fs.Bool("no-eval", false, "skip automatic post-run evaluation")
		videoSec   = fs.Int("video-seconds", 0, "override showcase video capture duration (seconds)")
		autoSubmit = fs.Bool("submit", false, "automatically submit results to cloud after eval")
	)
	// Support `lmark run <task> --flags` OR `lmark run --flags <task>`
	var taskArg string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") && taskArg == "" {
			taskArg = args[i]
		} else {
			flagArgs = append(flagArgs, args[i])
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if taskArg == "" && fs.NArg() > 0 {
		taskArg = fs.Arg(0)
	}
	if taskArg == "" {
		return fmt.Errorf("usage: lmark run <task-id|prompt.md> --harness <name> [--model <id>]")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	u := strings.TrimSpace(*userHandle)
	if u == "" {
		u = cfg.User
	}
	h := strings.TrimSpace(*harnessID)
	if h == "" {
		if *customCmd != "" {
			h = "custom"
		} else if cfg.DefaultHarness != "" {
			h = cfg.DefaultHarness
		} else {
			return fmt.Errorf("--harness is required (or run `lmark` for interactive wizard)")
		}
	}

	task, err := tasks.Load(taskArg)
	if err != nil {
		return err
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}

	bundle, err := runner.Execute(ctx, store, runner.RunRequest{
		Task:       task,
		User:       u,
		Harness:    h,
		Model:      strings.TrimSpace(*model),
		Effort:     strings.TrimSpace(*effort),
		Yolo:       *yolo,
		CustomCmd:  *customCmd,
		DisableHUD: *noHUD,
	})
	if err != nil {
		return err
	}
	fmt.Printf("\n✓ Run saved: %s (wall: %.1fs, files: %d, LOC: %d)\n",
		bundle.Meta.ID, bundle.Meta.WallSeconds, bundle.Meta.FilesChanged, bundle.Meta.SourceLOC)

	if !*noEval {
		fmt.Println("▶ Running automatic evaluation + showcase video capture...")
		ev, err := eval.Run(ctx, store, bundle.Meta.ID, eval.Options{VideoSeconds: *videoSec})
		if err != nil {
			return err
		}
		printEvalSummary(ev)
		bundle.Eval = &ev
	}

	if *autoSubmit {
		res, err := client.Submit(cfg.CloudURL, cfg.CloudToken, bundle)
		if err != nil {
			return err
		}
		bundle.Meta.SubmittedURL = res.URL
		_ = store.SaveMeta(bundle.Dir, bundle.Meta)
		fmt.Printf("✓ Submitted to cloud: %s\n", res.URL)
	}
	return nil
}

func cmdEval(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	videoSec := fs.Int("video-seconds", 0, "override showcase video capture duration (seconds)")
	skipVideo := fs.Bool("no-video", false, "skip showcase.mp4 capture")
	var runID string
	var flagArgs []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && runID == "" {
			runID = a
		} else {
			flagArgs = append(flagArgs, a)
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if runID == "" && fs.NArg() > 0 {
		runID = fs.Arg(0)
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}
	if runID == "" {
		runs, err := store.List("")
		if err != nil || len(runs) == 0 {
			return fmt.Errorf("no runs found; specify a run ID")
		}
		runID = runs[0].Meta.ID
	}
	fmt.Printf("▶ Evaluating %s...\n", runID)
	ev, err := eval.Run(ctx, store, runID, eval.Options{VideoSeconds: *videoSec, SkipVideo: *skipVideo})
	if err != nil {
		return err
	}
	printEvalSummary(ev)
	return nil
}

func cmdJudge(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("judge", flag.ExitOnError)
	harnessID := fs.String("harness", "", "judge agent harness (agy, claude, codex, omp, dsh, custom)")
	model := fs.String("model", "", "judge model")
	effort := fs.String("effort", "", "judge reasoning effort")
	yolo := fs.Bool("yolo", false, "auto-approve judge agent tool calls")
	customCmd := fs.String("cmd", "", "custom judge command template")
	noHUD := fs.Bool("no-hud", false, "disable PTY HUD")
	var runID string
	var flagArgs []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && runID == "" {
			runID = a
		} else {
			flagArgs = append(flagArgs, a)
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if runID == "" && fs.NArg() > 0 {
		runID = fs.Arg(0)
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}
	if runID == "" {
		runs, err := store.List("")
		if err != nil || len(runs) == 0 {
			return fmt.Errorf("no runs found; specify a run ID")
		}
		runID = runs[0].Meta.ID
	}
	h := strings.TrimSpace(*harnessID)
	if h == "" {
		if *customCmd != "" {
			h = "custom"
		} else {
			picked, err := pickJudgeHarnessInteractive()
			if err != nil {
				return err
			}
			h = picked
		}
	}
	rep, err := judge.Run(ctx, store, judge.Request{
		RunID:        runID,
		JudgeHarness: h,
		JudgeModel:   strings.TrimSpace(*model),
		Effort:       strings.TrimSpace(*effort),
		Yolo:         *yolo,
		CustomCmd:    *customCmd,
		DisableHUD:   *noHUD,
	})
	if err != nil {
		return err
	}
	fmt.Printf("\n✓ Judge verdict saved: overall=%.1f/100 (%s / %s)\n  %s\n",
		rep.Overall, rep.JudgeHarness, rep.JudgeModel, rep.Summary)
	return nil
}

func cmdServe(ctx context.Context, args []string, localView bool) error {
	fs := flag.NewFlagSet("view", flag.ExitOnError)
	defaultAddr := "127.0.0.1:4173"
	if !localView {
		defaultAddr = "0.0.0.0:8080"
	}
	addr := fs.String("addr", defaultAddr, "listen address")
	token := fs.String("token", os.Getenv("LMARK_SUBMIT_TOKEN"), "optional bearer token required for POST /api/v1/submissions")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}
	wfs, err := web.DistFS()
	if err != nil {
		return err
	}
	srv := server.New(server.Options{
		Store:       store,
		WebFS:       wfs,
		AllowSubmit: true,
		SubmitToken: *token,
		EnableLive:  localView,
	})
	defer srv.Close()

	httpSrv := &http.Server{Addr: *addr, Handler: srv.Handler()}
	go func() {
		<-ctx.Done()
		_ = httpSrv.Close()
	}()
	mode := "Local viewer + Blind Video Arena"
	if !localView {
		mode = "Cloud ranking + Blind Video Arena server"
	}
	fmt.Printf("lmark (%s)\n  http://%s\n  Store: %s\n", mode, *addr, store.Root)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func cmdSubmit(args []string) error {
	fs := flag.NewFlagSet("submit", flag.ExitOnError)
	cloudURL := fs.String("cloud", "", "cloud lmark server URL (defaults to config cloud_url)")
	token := fs.String("token", "", "bearer token (defaults to config cloud_token)")
	var runID string
	var flagArgs []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && runID == "" {
			runID = a
		} else {
			flagArgs = append(flagArgs, a)
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if runID == "" && fs.NArg() > 0 {
		runID = fs.Arg(0)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}
	if runID == "" {
		runs, err := store.List("")
		if err != nil || len(runs) == 0 {
			return fmt.Errorf("no runs found; specify a run ID")
		}
		runID = runs[0].Meta.ID
	}
	bundle, err := store.Load(runID)
	if err != nil {
		return err
	}
	url := strings.TrimSpace(*cloudURL)
	if url == "" {
		url = cfg.CloudURL
	}
	tok := strings.TrimSpace(*token)
	if tok == "" {
		tok = cfg.CloudToken
	}
	fmt.Printf("▶ Submitting %s (%s / %s / %s) to %s...\n",
		bundle.Meta.ID, bundle.Meta.User, bundle.Meta.Harness, bundle.Meta.Model, url)
	res, err := client.Submit(url, tok, bundle)
	if err != nil {
		return err
	}
	bundle.Meta.SubmittedURL = res.URL
	_ = store.SaveMeta(bundle.Dir, bundle.Meta)
	fmt.Printf("✓ Submitted! Cloud run ID: %s\n  %s\n", res.RunID, res.URL)
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	taskFilter := fs.String("task", "", "filter by task ID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, err := runstore.OpenDefault()
	if err != nil {
		return err
	}
	runs, err := store.List(*taskFilter)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		fmt.Println("No runs yet. Run `lmark` to start your first benchmark!")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN ID\tUSER\tHARNESS\tMODEL\tWALL\tEVAL\tVIDEO\tJUDGE")
	for _, r := range runs {
		evalStr := "-"
		vidStr := "-"
		if r.Eval != nil {
			if r.Eval.Passed {
				evalStr = fmt.Sprintf("PASS (%dt)", r.Eval.TestsPassed)
			} else {
				evalStr = "FAIL"
			}
			if r.Eval.VideoFile != "" {
				vidStr = "mp4"
			}
		}
		jStr := "-"
		if r.Judge != nil {
			jStr = fmt.Sprintf("%.1f", r.Judge.Overall)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%.1fs\t%s\t%s\t%s\n",
			r.Meta.ID, r.Meta.User, r.Meta.Harness, r.Meta.Model, r.Meta.WallSeconds, evalStr, vidStr, jStr)
	}
	return tw.Flush()
}

func cmdLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	u := fs.String("user", "", "your public handle for leaderboard submissions")
	cloud := fs.String("cloud", "", "cloud server URL")
	tok := fs.String("token", "", "cloud submission token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if *u != "" {
		cfg.User = *u
	}
	if *cloud != "" {
		cfg.CloudURL = *cloud
	}
	if *tok != "" {
		cfg.CloudToken = *tok
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	fmt.Printf("✓ Saved config (~/.lmark/config.json): user=%s cloud=%s\n", cfg.User, cfg.CloudURL)
	return nil
}

func printEvalSummary(ev runstore.EvalReport) {
	status := "FAIL"
	if ev.Passed {
		status = "PASS"
	}
	fmt.Printf("  Eval:   %s (build=%d, tests=%d pass/%d fail, http=%d, non-blank=%.1f%%, console_err=%d)\n",
		status, ev.BuildExit, ev.TestsPassed, ev.TestsFailed, ev.HTTPStatus, ev.NonBlankRatio*100, len(ev.ConsoleErrors))
	if ev.AvgFPS > 0 {
		fmt.Printf("  Perf:   %.1f FPS (p95 %.1f ms/frame)\n", ev.AvgFPS, ev.P95FrameMs)
	}
	if ev.VideoFile != "" {
		fmt.Printf("  Video:  %s\n", ev.VideoFile)
	}
	if ev.FailureReason != "" {
		fmt.Printf("  Reason: %s\n", ev.FailureReason)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "lmark: "+format+"\n", args...)
	os.Exit(1)
}
