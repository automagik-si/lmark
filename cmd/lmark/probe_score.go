package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/score"
	"automagik.si/lmark/internal/taskmanifest"
)

func probeScoreCommand(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	root := fs.String("verifier-root", "", "private verifier root outside repositories and jail mounts")
	hidden := fs.String("hidden-fixtures", gate.HiddenPath(), "private task fixtures directory")
	calibrate := command == "probe" && len(args) != 0 && args[0] == "calibrate"
	var ids probe.Controls
	var revision string
	var anchorSystem string
	switch {
	case calibrate:
		args = args[1:]
		fs.StringVar(&ids.Working, "viewer-control-1", "", "sealed task-maintainer viewer-control/1 run ID")
		fs.StringVar(&ids.Empty, "empty", "", "sealed empty submission run ID")
		fs.StringVar(&ids.BrokenTransfer, "broken-transfer", "", "sealed gate-passing oversized transfer control run ID")
		fs.StringVar(&ids.BrokenTests, "broken-tests", "", "sealed gate-passing broken test control run ID")
	case command == "probe":
		fs.StringVar(&revision, "replay", "", "private report digest whose seed and inputs should be replayed")
	case command == "score":
		fs.StringVar(&revision, "probe-report", "", "private probe report digest (default latest)")
		fs.StringVar(&anchorSystem, "anchor-system", "", "register the lead-declared Inkling-2-Mini system key for anchor/0")
	}
	pos := parse(fs, args)
	if calibrate && (len(pos) != 0 || ids.Working == "" || ids.Empty == "" || ids.BrokenTransfer == "" || ids.BrokenTests == "") {
		return fmt.Errorf("usage: lmark probe calibrate --viewer-control-1 ID --empty ID --broken-transfer ID --broken-tests ID")
	}
	if !calibrate && len(pos) != 1 {
		return fmt.Errorf("usage: lmark %s [flags] <run-id>", command)
	}
	if revision != "" && !probe.IsDigest(revision) {
		return fmt.Errorf("expected a sha256 report digest")
	}
	repo, err := runner.RepoRoot()
	if err != nil {
		return err
	}
	*hidden = hiddenFixtures(*hidden)
	commit, _ := runner.RunnerCommit(repo)
	if commit == "" {
		return fmt.Errorf("lmark scorer checkout has no Git revision")
	}
	runs := runner.Store()
	s, err := openVerifier(*root, repo, *hidden)
	if err != nil {
		return err
	}
	defer s.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	opts := probe.Options{Repo: repo, Hidden: *hidden, Commit: commit}
	if calibrate {
		result, err := s.Calibrate(ctx, runs, opts, ids)
		if err != nil {
			return err
		}
		for _, id := range []string{"viewer.transfer", "viewer.tests"} {
			receipt := result[id]
			fmt.Printf("%s calibrated=%t %s\n", id, receipt.Passed, receipt.Digest)
		}
		if !result["viewer.transfer"].Passed || !result["viewer.tests"].Passed {
			return fmt.Errorf("calibration incomplete")
		}
		return nil
	}
	r, err := probe.LoadRun(runs, pos[0])
	if err != nil {
		return err
	}
	defer r.Close()
	if command == "probe" {
		opts.Replay = revision
		p, digest, err := s.Probe(ctx, r, opts)
		if err != nil {
			return err
		}
		fmt.Printf("%s · %s\n", p, digest)
		counts := probe.Summary(p)
		for _, d := range probe.Definitions() {
			n := counts[d.ID]
			fmt.Printf("%-20s pass=%d fail=%d unverified=%d skipped=%d\n", d.ID, n["pass"], n["fail"], n["unverified"], n["skipped"])
		}
		return nil
	}
	p, err := score.Create(s, r, runs, commit, anchorSystem, revision)
	if err != nil {
		return err
	}
	display := "null"
	if p.Score != nil {
		display = fmt.Sprint(*p.Score)
	}
	fmt.Printf("%s · %s · score %s · %s · %s\n", p.RunID, p.Label, display, p.Status, p.ID)
	for _, missing := range p.Reasons {
		if missing.Field != "arena_snapshot" && missing.Field != "judge_snapshot" {
			fmt.Printf("  %s: %s\n", missing.Field, missing.Reason)
		}
	}
	for _, reason := range p.Zero {
		fmt.Printf("  %s\n", reason)
	}
	return nil
}

func hiddenFixtures(path string) string {
	if path != "" {
		return path
	}
	return filepath.Join(taskmanifest.MainCheckout(), "tasks", "01-viewer", "hidden", "fixtures")
}

func openVerifier(root, repo, hidden string) (*probe.Store, error) {
	var runtimeMounts []string
	if _, lock, err := taskmanifest.Load(repo, "01-viewer"); err == nil {
		home, _ := os.UserHomeDir()
		for _, name := range []string{"node", "chromium"} {
			pin, _ := lock[name].(map[string]any)
			if path, ok := pin["path"].(string); ok {
				if suffix, ok := strings.CutPrefix(path, "~/"); ok {
					path = filepath.Join(home, suffix)
				}
				runtimeMounts = append(runtimeMounts, path)
			}
		}
	}
	return probe.OpenStore(root, repo, runner.Store(), runner.JailRoot(), append(runtimeMounts, hidden)...)
}
