package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/judge"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/scrub"
)

const judgeUsage = `usage:
  lmark blind --task-1-judge --plan NAME
  lmark judge freeze --plan NAME [--verifier-root DIR]
  lmark judge run [--verifier-root DIR] <manifest-digest>
  lmark judge replay [--verifier-root DIR] <manifest-digest>
  lmark judge review --plan NAME <manifest-digest>
  lmark judge reconcile --plan NAME <manifest-digest>

Judge plans are private 0600 JSON basenames under judge/plans. All judge data
stays in the private verifier root. Run and replay return a snapshot digest
and exit 1 if a scheduled pair is pending.`

func judgeCommand(args []string, out, errOut io.Writer) int {
	fail := func(reason string) int {
		fmt.Fprintln(errOut, "lmark judge:", reason)
		return 2
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprintln(out, judgeUsage)
		return 0
	}
	action, args := args[0], args[1:]
	fs := flag.NewFlagSet("judge", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("verifier-root", os.Getenv("LMARK_VERIFIER_ROOT"), "private verifier root")
	var plan string
	switch action {
	case "freeze", "review", "reconcile":
		fs.StringVar(&plan, "plan", "", "private plan basename")
	case "run", "replay":
	default:
		return fail(judgeUsage)
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return fail(judgeUsage)
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos, args = append(pos, args[0]), args[1:]
	}
	if (action == "freeze" || action == "review" || action == "reconcile") && (plan == "" || !scrub.SafePlanName(plan)) {
		return fail(judgeUsage)
	}
	if action == "freeze" && len(pos) != 0 || action != "freeze" && (len(pos) != 1 || !probe.IsDigest(pos[0])) {
		return fail(judgeUsage)
	}
	repo, err := runner.RepoRoot()
	if err != nil {
		return fail("repository unavailable")
	}
	hidden := hiddenFixtures(gate.HiddenPath())
	store, err := openVerifier(*root, repo, hidden)
	if err != nil {
		return fail("private verifier root unavailable")
	}
	defer store.Close()
	r := judge.Runner{Blind: blind.Packager{Store: store}}
	if action == "freeze" || action == "run" || action == "review" {
		r.Blind, err = newBlindPackager(store, repo, hidden)
		if err != nil {
			return fail(err.Error())
		}
		r.Commit, _ = runner.RunnerCommit(repo)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	read := func(value any) bool {
		return scrub.ReadPrivateJSON(store.Root, "judge/plans/"+plan, value) == nil
	}
	var id string
	var pending bool
	switch action {
	case "freeze":
		var spec judge.Plan
		if !read(&spec) {
			return fail("private judge schedule could not be read")
		}
		id, err = r.Freeze(ctx, spec)
	case "run", "replay":
		id, pending, err = r.Run(ctx, pos[0], action == "replay")
	case "review":
		var spec judge.Review
		if !read(&spec) {
			return fail("private grader review could not be read")
		}
		id, err = r.Review(ctx, pos[0], spec)
	case "reconcile":
		var spec struct {
			judge.Reconciliation
			ReceiptFile string `json:"private_receipt_file"`
		}
		if !read(&spec) || spec.ReceiptFile == "" || !scrub.SafePlanName(spec.ReceiptFile) {
			return fail("private judge reconciliation could not be read")
		}
		var receipt []byte
		receipt, err = scrub.ReadPinned(store.Root, "judge/plans/"+spec.ReceiptFile, spec.Receipt, 1<<20)
		if err == nil {
			err = r.Reconcile(ctx, pos[0], spec.Reconciliation, receipt)
		}
		id = spec.Attempt
	}
	if err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(out, id)
	if pending {
		return 1
	}
	return 0
}
