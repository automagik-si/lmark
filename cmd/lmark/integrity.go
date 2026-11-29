package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/runner"
)

func integrityFlag(fs *flag.FlagSet, enabled *bool) {
	fs.BoolVar(enabled, "integrity-audit", false, "collect host-side file and network evidence for RFC-0015")
}

func integrityCommand(args []string) {
	if len(args) > 0 && args[0] == "canary-agent" {
		os.Exit(integrity.Canary(args[1:], os.Stderr))
	}
	if err := scanIntegrity(args); err != nil {
		die(err)
	}
}

func scanIntegrity(args []string) error {
	fs := flag.NewFlagSet("integrity", flag.ExitOnError)
	root := fs.String("verifier-root", "", "private verifier root outside repositories and jail mounts")
	revision := fs.String("probe-report", "", "specific probe report digest (default latest)")
	var bundles list
	fs.Var(&bundles, "probe-audit", "additional checksummed probe audit bundle (repeatable)")
	pos := parse(fs, args)
	if len(pos) != 1 || !integrity.ValidRunID(pos[0]) {
		return fmt.Errorf("usage: lmark integrity [--verifier-root DIR] <task>/<system>/<n>")
	}
	if *revision != "" && !probe.IsDigest(*revision) {
		return fmt.Errorf("expected a sha256 probe report digest")
	}
	repo, err := runner.RepoRoot()
	if err != nil {
		return err
	}
	store, err := openVerifier(*root, repo, hiddenFixtures(gate.HiddenPath()))
	if err != nil {
		return err
	}
	defer store.Close()
	run, err := probe.LoadRun(runner.Store(), pos[0])
	if err != nil {
		return err
	}
	defer run.Close()
	for i, path := range bundles {
		path, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		path, err = filepath.Abs(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(store.Path, path)
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("an additional probe audit bundle must be under the private verifier root")
		}
		bundles[i] = path
	}
	report, err := integrity.Scan(repo, run, store, *revision, bundles...)
	if err != nil {
		return err
	}
	digest, err := store.Put("integrity-reports", report)
	if err != nil {
		return err
	}
	path := filepath.Join("integrity", run.RunID, "integrity.json")
	if err := store.Publish(path, report); err != nil {
		return err
	}
	data, err := store.ReadFile(filepath.Join("integrity-reports", strings.TrimPrefix(digest, "sha256:")))
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Saved private integrity report to", filepath.Join(store.Path, path))
	_, err = fmt.Fprintln(os.Stdout, string(data))
	return err
}
