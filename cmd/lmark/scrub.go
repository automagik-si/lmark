package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/scrub"
)

var sha256Pin = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func scrubCommand(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("scrub", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // Generic errors keep positional arguments out of logs.
	stage := fs.String("stage", "", "private candidate directory")
	root := fs.String("verifier-root", os.Getenv("LMARK_VERIFIER_ROOT"), "private verifier root")
	plan := fs.String("plan", "", "0600 plan basename under scrub/plans")
	check := fs.String("check", "", "previous receipt digest")
	release := fs.Bool("release-check", false, "apply local release queue gates")
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			fmt.Fprintln(errOut, "lmark scrub: invalid usage")
			return 2
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	fail := func(reason string) int {
		fmt.Fprintln(errOut, "lmark scrub:", reason)
		return 2
	}
	if len(pos) != 1 || *stage == "" || (*release && *check == "") || (*check != "" && !sha256Pin.MatchString(*check)) ||
		!scrub.SafePlanName(*plan) {
		return fail("usage: lmark scrub <run-id|run-dir> --stage DIR [--verifier-root DIR] [--plan NAME] [--check DIGEST] [--release-check]")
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
	stagePath, err := scrub.StagePath(store.Path, *stage)
	if err != nil {
		return fail("private stage path unavailable")
	}
	if info, err := os.Lstat(stagePath); err == nil && !info.IsDir() || *check != "" && err != nil {
		return fail("private stage path unavailable")
	}
	stageStore, err := openVerifier(stagePath, repo, hidden)
	if err != nil {
		return fail("private stage must be outside repositories, run stores and mounted paths with mode 0700")
	}
	defer stageStore.Close()
	if *check == "" && !scrub.StageIsEmpty(stageStore.Root) {
		return fail("private stage must be empty")
	}
	var id string
	var runDir string
	if st, err := os.Stat(pos[0]); err == nil && st.IsDir() {
		runDir = pos[0]
	} else if integrity.ValidRunID(pos[0]) {
		id, runDir = pos[0], runner.RunDir(pos[0])
	} else {
		return fail("run directory or ID unavailable")
	}
	binary, err := os.Executable()
	if err != nil {
		return fail("could not identify the scrub scanner")
	}
	scanner, err := scrub.RunningBinaryDigest()
	if err != nil {
		return fail("could not identify the scrub scanner")
	}
	options := scrub.Options{RunDir: runDir, RunID: id, Verifier: store, Stage: stageStore,
		ScannerDigest: scanner, Verify: scrub.OfflineVerifier(binary, store, id), Aliases: localAliases(runner.Store()),
		Plan: scrub.Plan{Version: "scrub-plan/1", WithholdMedia: "Media withheld because local frame clearance is unavailable."}}
	if err := scrub.ReadConfig(&options, *plan); err != nil {
		return fail(err.Error())
	}
	local := scrub.LocalDictionary(repo, runner.Store(), store.Path, options.Aliases)
	options.Dictionary.Infrastructure = append(options.Dictionary.Infrastructure, local.Infrastructure...)
	options.Dictionary.Identity = append(options.Dictionary.Identity, local.Identity...)
	if *check == "" {
		// Configured restricted literals stay in the operator's dictionary.
		// This file keeps only the observed local facts used for this scan.
		facts := struct {
			Dictionary scrub.Dictionary    `json:"dictionary"`
			Aliases    map[string][]string `json:"aliases"`
		}{local, options.Aliases}
		if err := store.Publish("scrub/local-facts.json", facts); err != nil {
			return fail("private local match dictionary could not be saved")
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *check != "" {
		code, err := scrub.Check(ctx, options, *check, *release)
		if err != nil {
			fmt.Fprintln(errOut, "lmark scrub:", err)
		}
		return code
	}
	report, receipt, err := scrub.Stage(ctx, options)
	if err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(out, receipt)
	return report.Exit
}

func localAliases(store string) map[string][]string {
	aliases := map[string][]string{}
	p := filepath.Join(store, "hosts.private.json")
	if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm() == 0o600 && st.Size() < 1<<20 {
		b, err := os.ReadFile(p)
		var recorded map[string]string
		if err == nil && json.Unmarshal(b, &recorded) == nil {
			for _, alias := range []string{"build-01", "inference-01"} {
				text := recorded[alias]
				host, _, _ := strings.Cut(text, " ")
				short, _, _ := strings.Cut(host, ".")
				if beforeColon, _, ok := strings.Cut(short, ":"); ok {
					short = beforeColon
				}
				aliases[alias] = append(aliases[alias], text, host, short)
			}
		}
	}
	host, _ := os.Hostname()
	if host != "" {
		aliases["build-01"] = append(aliases["build-01"], host)
	}
	return aliases
}
