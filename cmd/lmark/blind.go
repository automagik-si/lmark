package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/judge"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/scrub"
	"automagik.si/lmark/internal/taskmanifest"
)

const blindUsage = `usage:
  lmark blind --plan NAME [--task-1-judge] [--verifier-root DIR] [<run-id> [<run-id>]]
  lmark blind handoff --recipient NAME --order A|AB|BA <package-digest>
  lmark blind cite --recipient NAME --order A|AB|BA --side A|B --path PATH --line N [--last-line N] <package-digest>
  lmark blind register --plan NAME
  lmark blind leakage --plan NAME

All plans are 0600 JSON basenames in blind/plans under the private verifier root.
The optional run IDs must match the chosen order in the packaging plan.`

func blindCommand(args []string, out, errOut io.Writer) int {
	action := "stage"
	if len(args) > 0 {
		switch args[0] {
		case "handoff", "cite", "register", "leakage":
			action, args = args[0], args[1:]
		case "-h", "--help", "help":
			fmt.Fprintln(out, blindUsage)
			return 0
		}
	}
	fs := flag.NewFlagSet("blind", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("verifier-root", os.Getenv("LMARK_VERIFIER_ROOT"), "private verifier root")
	var plan, recipient, order, side, path string
	var first, last int
	var taskJudge bool
	switch action {
	case "stage", "register", "leakage":
		fs.StringVar(&plan, "plan", "", "private plan basename")
	case "handoff", "cite":
		fs.StringVar(&recipient, "recipient", "", "local rehearsal recipient")
		fs.StringVar(&order, "order", "", "request order")
	}
	if action == "stage" {
		fs.BoolVar(&taskJudge, "task-1-judge", false, "use the pinned task-1 judge request fields")
	}
	if action == "cite" {
		fs.StringVar(&side, "side", "", "cited side")
		fs.StringVar(&path, "path", "", "blinded source path")
		fs.IntVar(&first, "line", 0, "first cited line")
		fs.IntVar(&last, "last-line", 0, "last cited line")
	}
	fail := func(reason string) int {
		fmt.Fprintln(errOut, "lmark blind:", reason)
		return 2
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return fail(blindUsage)
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	switch action {
	case "stage", "register", "leakage":
		if plan == "" || !scrub.SafePlanName(plan) || (action != "stage" && len(pos) != 0) || len(pos) > 2 {
			return fail(blindUsage)
		}
	default:
		if len(pos) != 1 || !probe.IsDigest(pos[0]) || recipient == "" || order != "A" && order != "AB" && order != "BA" {
			return fail(blindUsage)
		}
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
	p, err := newBlindPackager(store, repo, hidden)
	if err != nil {
		return fail(err.Error())
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	read := func(value any) error { return scrub.ReadPrivateJSON(store.Root, "blind/plans/"+plan, value) }
	switch action {
	case "stage":
		var spec blind.Plan
		if err := read(&spec); err != nil {
			return fail("private packaging plan could not be read")
		}
		if len(pos) != 0 {
			if len(pos) != len(spec.Runs) {
				return fail("run arguments differ from the private plan")
			}
			for i, id := range pos {
				if id != spec.Runs[i].ID {
					return fail("run arguments differ from the chosen order")
				}
			}
		}
		if taskJudge {
			pinned := judge.BlindPlan(spec.Runs)
			pinned.Dictionary = spec.Dictionary
			spec = pinned
		}
		pin, code, err := p.Stage(ctx, spec)
		if err != nil {
			return fail(err.Error())
		}
		fmt.Fprintln(out, pin)
		return code
	case "handoff":
		var receipt string
		err := p.Handoff(ctx, pos[0], recipient, order, func(body []byte) error {
			var err error
			receipt, err = store.PutBytes("blind/local-double", body)
			return err
		})
		if err != nil {
			return fail(err.Error())
		}
		fmt.Fprintln(out, receipt)
	case "cite":
		if last == 0 {
			last = first
		}
		citation, err := p.Cite(ctx, pos[0], recipient, order, side, path, first, last, nil)
		if err != nil {
			return fail(err.Error())
		}
		if err := json.NewEncoder(out).Encode(citation); err != nil {
			return fail("private citation could not be emitted")
		}
	case "register":
		var spec blind.CohortPlan
		if err := read(&spec); err != nil {
			return fail("private cohort plan could not be read")
		}
		pin, err := p.Register(ctx, spec)
		if err != nil {
			return fail(err.Error())
		}
		fmt.Fprintln(out, pin)
	case "leakage":
		var spec blind.PackageSet
		if err := read(&spec); err != nil {
			return fail("private trial package list could not be read")
		}
		pin, hold, err := p.Evaluate(ctx, spec)
		if err != nil {
			return fail(err.Error())
		}
		fmt.Fprintln(out, pin)
		if hold {
			return 1
		}
	}
	return 0
}

func newBlindPackager(store *probe.Store, repo, hidden string) (blind.Packager, error) {
	binary, err := os.Executable()
	if err != nil {
		return blind.Packager{}, errors.New("could not identify the local verifier")
	}
	scanner, err := scrub.RunningBinaryDigest()
	if err != nil {
		return blind.Packager{}, errors.New("could not identify the scrub scanner")
	}
	options := scrub.Options{Verifier: store, Aliases: localAliases(runner.Store())}
	if err := scrub.ReadConfig(&options, ""); err != nil {
		return blind.Packager{}, err
	}
	local := scrub.LocalDictionary(repo, runner.Store(), store.Path, options.Aliases)
	options.Dictionary.Identity = append(options.Dictionary.Identity, local.Identity...)
	options.Dictionary.Infrastructure = append(options.Dictionary.Infrastructure, local.Infrastructure...)
	hiddenFiles, err := taskmanifest.Listing(hidden)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || gate.HiddenPath() != "") {
		return blind.Packager{}, errors.New("private fixture inventory unavailable")
	}
	var digests []string
	for _, file := range hiddenFiles {
		digests = append(digests, "sha256:"+file.SHA256)
	}
	slices.Sort(digests)
	return blind.Packager{Store: store, Repo: repo, ScannerDigest: scanner, Dictionary: options.Dictionary, HiddenDigests: slices.Compact(digests),
		Verify: func(run string) scrub.VerifySeal { return scrub.OfflineVerifier(binary, store, run) }}, nil
}
