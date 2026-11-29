package main

import (
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"

	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/stability"
	"automagik.si/lmark/internal/tuning"
	"automagik.si/lmark/internal/verdict"
)

func verdictCommand(cmd string, args []string) error {
	if len(args) != 2 || args[0] != "verdict" {
		return fmt.Errorf("usage: lmark %s verdict <plan.json>", cmd)
	}
	if cmd == "experiment" {
		return experimentVerdict(args[1])
	}
	return seriesVerdict(args[1])
}

func experimentVerdict(path string) error {
	plan, err := tuning.ReadPlan(path)
	if err != nil {
		return err
	}
	result, err := tuning.Evaluate(plan, runner.Store())
	if err != nil {
		return err
	}
	out, err := verdict.Write(path, result)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "Experiment\t%s\nOutcome\t%s\n", plan.ID, result.Outcome)
	fmt.Fprintln(w, "Arm\tAttempts (A)\tPasses (P)\tGated done (G)\tMedian (s)\tMAD (s)\tMedian output")
	for _, name := range []string{tuning.Baseline, tuning.Candidate} {
		a := result.Arms[name]
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%s\t%s\t%s\n", name, a.A, a.P, a.G,
			number(a.MedianWall), number(a.WallMAD), number(a.MedianOutput))
	}
	return printVerdict(w, result.Guards, out)
}

func seriesVerdict(path string) error {
	plan, err := stability.ReadPlan(path)
	if err != nil {
		return err
	}
	result, err := stability.Evaluate(plan, runner.Store())
	if err != nil {
		return err
	}
	out, err := verdict.Write(path, result)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "Series\t%s\nOutcome\t%s\n", plan.ID, result.Outcome)
	fmt.Fprintln(w, "Attempts logged\tDeclared N\tSample CV\tMax/min\tMin/max (%)\tSoak coverage (s)")
	var cv, ratio, inverse, covered *float64
	if result.Spread != nil {
		cv, ratio, inverse = &result.Spread.CV, result.Spread.MaxOverMin, &result.Spread.MinOverMaxPct
	}
	if result.Soak != nil {
		covered = result.Soak.Coverage
	}
	fmt.Fprintf(w, "%d\t%d\t%s\t%s\t%s\t%s\n", len(result.Block), plan.N,
		number(cv), number(ratio), number(inverse), number(covered))
	for _, gap := range result.Gaps {
		if gap.Source == "manual_override" {
			fmt.Fprintf(w, "Gap before %s\tmanual override\n", gap.BeforeRun)
		}
	}
	return printVerdict(w, result.Guards, out)
}

func printVerdict(w *tabwriter.Writer, guards []verdict.Guard, path string) error {
	for _, g := range guards {
		if g.Status != verdict.Pass {
			fmt.Fprintf(w, "%s\t%s\t%s\n", g.Name, g.Status, g.Reason)
		}
	}
	fmt.Fprintf(w, "JSON verdict\t%s\n", path)
	return w.Flush()
}

func number(value *float64) string {
	if value == nil {
		return "-"
	}
	return strconv.FormatFloat(*value, 'g', 5, 64)
}
