package cli

import (
	"flag"
	"strings"
	"testing"
)

func TestBuildPaneJobsAndQuoting(t *testing.T) {
	scenes := []string{"r-rain-window", "r-glass-counter", "r-wet-lot", "dusk-regatta", "last-call"}
	jobs := BuildPaneJobs(scenes, SuitePaneOpts{
		Harness:  "claude",
		Model:    "model-alpha",
		Effort:   "high",
		User:     "demo",
		Yolo:     true,
		Headless: true,
	})
	if len(jobs) != 5 {
		t.Fatalf("expected 5 pane jobs, got %d", len(jobs))
	}
	wantLabels := []string{"R1", "R2", "R3", "C1", "C2"}
	for i, j := range jobs {
		if j.Label != wantLabels[i] {
			t.Fatalf("job[%d] label=%q want %q", i, j.Label, wantLabels[i])
		}
		cmd := buildPaneShellCommand("/usr/local/bin/realism-bench", j, "/tmp/suite-test")
		for _, want := range []string{"REALISM_BENCH_SUITE_DIR='/tmp/suite-test'", "'run'", "'" + scenes[i] + "'", "'--harness'", "'claude'", "'--model'", "'model-alpha'", "'--headless'"} {
			if !strings.Contains(cmd, want) {
				t.Fatalf("pane command missing %s: %s", want, cmd)
			}
		}
	}

	// Verify single-quote escaping safety
	quoted := shellQuote("foo'bar baz")
	if quoted != `'foo'"'"'bar baz'` {
		t.Fatalf("unexpected shellQuote output: %s", quoted)
	}
}

func TestSplitPositionalAndFlagsDoesNotStealFlagValues(t *testing.T) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	all := fs.Bool("all", false, "")
	harness := fs.String("harness", "", "")
	model := fs.String("model", "", "")

	pos, fl := splitPositionalAndFlags(fs, []string{"--all", "--harness", "claude", "--model", "model-alpha"})
	if len(pos) != 0 {
		t.Fatalf("expected 0 positional args, got %v", pos)
	}
	if err := fs.Parse(fl); err != nil {
		t.Fatal(err)
	}
	if !*all || *harness != "claude" || *model != "model-alpha" {
		t.Fatalf("parsed wrong values: all=%v harness=%q model=%q", *all, *harness, *model)
	}

	// Also works when positional arg appears between flags
	fs2 := flag.NewFlagSet("run", flag.ContinueOnError)
	h2 := fs2.String("harness", "", "")
	pos2, fl2 := splitPositionalAndFlags(fs2, []string{"--harness", "codex", "r-glass-counter"})
	if err := fs2.Parse(fl2); err != nil {
		t.Fatal(err)
	}
	if len(pos2) != 1 || pos2[0] != "r-glass-counter" || *h2 != "codex" {
		t.Fatalf("unexpected mixed parse: pos=%v harness=%q", pos2, *h2)
	}
}
