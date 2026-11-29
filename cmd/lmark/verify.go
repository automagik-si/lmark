package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/runner"
)

func recordFlag(fs *flag.FlagSet, enabled *bool) {
	fs.BoolVar(enabled, "record", false, "capture relay entities and shadow snapshots for a private record/1 seal")
}

func verifyRecord(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	root := fs.String("verifier-root", "", "private verifier directory")
	pos := parse(fs, args)
	if len(pos) != 1 {
		die(fmt.Errorf("usage: lmark verify [--verifier-root DIR] <run-id>"))
	}
	v := record.Verification{Run: pos[0], Reasons: []string{"runner_context_unavailable"}}
	if r, err := runner.New(newTel); err == nil {
		v = r.VerifyRecord(*root, pos[0])
	}
	if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
		die(err)
	}
	if !v.OK() {
		os.Exit(1)
	}
}
