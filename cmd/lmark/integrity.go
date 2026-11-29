package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/runner"
)

func integrityFlag(fs *flag.FlagSet, enabled *bool) {
	fs.BoolVar(enabled, "integrity-audit", false, "collect host-side file and network evidence for RFC-0015")
}

func integrityCommand(args []string) {
	if len(args) > 0 && args[0] == "canary-agent" {
		os.Exit(integrity.Canary(args[1:], os.Stderr))
	}
	fs := flag.NewFlagSet("integrity", flag.ExitOnError)
	var bundles list
	fs.Var(&bundles, "probe-audit", "private checksummed probe audit bundle linked to the record (repeatable)")
	pos := parse(fs, args)
	if len(pos) != 1 || !integrity.ValidRunID(pos[0]) {
		die(fmt.Errorf("usage: lmark integrity <task>/<system>/<n>"))
	}
	runID := pos[0]
	repo, err := runner.RepoRoot()
	if err != nil {
		die(err)
	}
	result, err := integrity.Scan(repo, runner.RunDir(runID), runID, bundles...)
	if err != nil {
		die(err)
	}
	parent := filepath.Join(runner.Store(), "derived", filepath.FromSlash(runID))
	if err := os.MkdirAll(parent, 0o700); err != nil {
		die(err)
	}
	output, err := os.MkdirTemp(parent, "integrity-")
	if err != nil {
		die(err)
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		die(err)
	}
	data = append(data, '\n')
	path := filepath.Join(output, "report.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		die(err)
	}
	fmt.Fprintln(os.Stderr, "Saved private integrity report to", path)
	os.Stdout.Write(data)
}
