package repeats

import (
	"fmt"
	"math/big"
	"reflect"
	"strconv"
	"testing"

	"automagik.si/lmark/internal/endstate"
	"automagik.si/lmark/internal/rating"
	"automagik.si/lmark/internal/score"
	"automagik.si/lmark/internal/verdict"
)

func rational(text string) *big.Rat {
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		panic("invalid test rational")
	}
	return value
}

func scoreAttempt(n int, layer string) Attempt {
	return Attempt{
		RunID: "viewer/test-system/" + strconv.Itoa(n), RankedLaunch: true, Started: true,
		End: endstate.Outcome{State: endstate.Done, ChargedTo: "system"}, Gate: verdict.Pass,
		Score: &score.Result{Status: "scored", Layer: &layer}, ScoreSnapshotID: fmt.Sprintf("synthetic-score-%d", n),
	}
}

func requireSummary(t *testing.T, s Summary, mean, low, high string) {
	t.Helper()
	if s.Pending != "" || s.Mean == nil || s.CI95 == nil || s.Mean.Cmp(rational(mean)) != 0 ||
		s.CI95.Lower.Cmp(rational(low)) != 0 || s.CI95.Upper.Cmp(rational(high)) != 0 ||
		s.Method != "exact" || s.DrawCount != 3125 || s.Seed != 0 {
		t.Fatalf("summary = %+v, want mean %s [%s, %s]", s, mean, low, high)
	}
}

func TestSlotLedger(t *testing.T) {
	infra := scoreAttempt(1, "1000")
	infra.End = endstate.Outcome{State: endstate.InfraFail, ChargedTo: "infra", Reason: "synthetic host interruption"}
	infra.Gate, infra.Score, infra.ScoreSnapshotID = verdict.Unverified, nil, ""
	rerun := scoreAttempt(2, "1000")
	rerun.RerunOf = infra.RunID
	failed := scoreAttempt(3, "1000")
	failed.End = endstate.Outcome{State: endstate.Stalled, ChargedTo: "system"}
	failed.Gate, failed.Score, failed.ScoreSnapshotID = verdict.Fail, nil, ""
	failed.CapHits = []string{"synthetic cap"}
	histories := Histories{
		{infra, rerun}, {failed}, {scoreAttempt(4, "1000")}, {scoreAttempt(5, "1000")}, {scoreAttempt(6, "1000")},
	}
	out, err := SummarizeLedger(histories)
	if err != nil {
		t.Fatal(err)
	}
	requireSummary(t, out.Score, "800", "400", "1000")
	if out.Counted[0].RunID != rerun.RunID || out.Counted[1].RunID != failed.RunID ||
		out.Passes != 4 || out.GateFailures != 1 || out.PassFive != Failed || out.Showcase.RunID != rerun.RunID ||
		out.All != (FailureRate{2, 6}) || out.SystemGate != (FailureRate{1, 5}) {
		t.Fatalf("ledger = %+v", out)
	}
	t.Logf("example mean %s, CI [%s, %s], gate %d/5, rates %d/%d and %d/%d, showcase %s",
		out.Score.Mean.RatString(), out.Score.CI95.Lower.RatString(), out.Score.CI95.Upper.RatString(), out.Passes,
		out.SystemGate.Failures, out.SystemGate.Attempts, out.All.Failures, out.All.Attempts, out.Showcase.RunID)

	byRun := map[string]Observation{}
	for _, a := range out.Counted {
		byRun[a.RunID] = Observation{Value: rational("0")}
	}
	byRun[failed.RunID] = Observation{Exclusion: "failed app gate"}
	byRun[infra.RunID] = Observation{Value: rational("100")}
	layer, err := out.SummarizeLayer(byRun)
	if err != nil {
		t.Fatal(err)
	}
	requireSummary(t, layer, "0", "0", "0")
	if layer.Eligible != 4 || layer.EmptyDraws != 1 || layer.Exclusions[1] != "failed app gate" {
		t.Fatalf("conditional layer = %+v", layer)
	}
	t.Logf("conditional layer %d/5 eligible, %d empty of %d draws", layer.Eligible, layer.EmptyDraws, layer.DrawCount)

	unknown := scoreAttempt(7, "1000")
	unknown.Gate, unknown.Score, unknown.ScoreSnapshotID = verdict.Unverified, nil, ""
	histories[1] = []Attempt{unknown}
	out, err = SummarizeLedger(histories)
	if err != nil || out.Counted[1] == nil || out.UnverifiedScore != 1 || out.Score.Pending == "" ||
		out.Score.Mean != nil || out.Score.CI95 != nil || out.PassFive != Pending || out.MissingGate != 1 {
		t.Fatalf("unverified build = %+v, err %v", out, err)
	}
	histories[1] = append(histories[1], scoreAttempt(8, "1000"))
	if _, err := SummarizeLedger(histories); err == nil {
		t.Fatal("an unverified build could be replaced by a sixth counted attempt")
	}
	histories[1] = []Attempt{scoreAttempt(7, "1000")}
	hard := &histories[1][0]
	hard.HardFindings, hard.Score, hard.ScoreSnapshotID = []string{"hard/synthetic"}, nil, ""
	out, err = SummarizeLedger(histories)
	if err != nil || out.PassFive != PassFive || out.Hard != 1 {
		t.Fatalf("passing gate with hard finding = %+v, err %v", out, err)
	}
	requireSummary(t, out.Score, "800", "400", "1000")

	histories[0] = []Attempt{infra}
	out, err = SummarizeLedger(histories)
	if err != nil || out.Unfilled != 1 || out.PassFive != Pending || out.Counted[0] != nil {
		t.Fatalf("unfilled infra slot = %+v, err %v", out, err)
	}
	rerun.RerunOf = "viewer/test-system/9"
	histories[0] = []Attempt{infra, rerun}
	if _, err := SummarizeLedger(histories); err == nil {
		t.Fatal("accepted unlinked infra rerun")
	}
	rerun.RerunOf, rerun.RankedLaunch = infra.RunID, false
	histories[0] = []Attempt{infra, rerun}
	if _, err := SummarizeLedger(histories); err == nil {
		t.Fatal("ineligible launch could fill a slot")
	}
	inProgress := Attempt{RunID: "viewer/test-system/2", RerunOf: infra.RunID, RankedLaunch: true, Started: true}
	histories[0] = []Attempt{infra, inProgress}
	out, err = SummarizeLedger(histories)
	if err != nil || out.Unfilled != 1 || out.Counted[0] != nil || out.PassFive != Pending ||
		out.All != (FailureRate{2, 6}) {
		t.Fatalf("unfinished rerun = %+v, err %v", out, err)
	}
}

func TestUnroundedStoredScores(t *testing.T) {
	vals := [Slots]string{"201/4", "203/4", "52", "53", "54"}
	var histories Histories
	for i, val := range vals {
		histories[i] = []Attempt{scoreAttempt(i+1, val)}
		display := 999
		histories[i][0].Score.Score = &display
	}
	got, err := SummarizeLedger(histories)
	if err != nil || got.Score.Mean.Cmp(rational("52")) != 0 || got.Showcase.RunID != histories[4][0].RunID {
		t.Fatalf("unrounded score snapshot = %+v, err %v", got, err)
	}
}

func summaryFrom(t *testing.T, values ...string) Summary {
	t.Helper()
	var observations [Slots]Observation
	for i, value := range values {
		if value == "" {
			observations[i].Exclusion = "synthetic layer exclusion"
		} else {
			observations[i].Value = rational(value)
		}
	}
	s, err := Summarize(observations)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFlatAndConditionalCohorts(t *testing.T) {
	a := summaryFrom(t, "50", "50", "50", "50", "50")
	b := summaryFrom(t, "50", "50", "50", "50", "50")
	c := summaryFrom(t, "100", "100", "100", "100", "100")
	requireSummary(t, a, "50", "50", "50")
	rank, err := RankCohort(map[string]Summary{"A": a, "B": b, "C": c}, HigherIsBetter)
	want := map[string]RankRange{"A": {2, 3}, "B": {2, 3}, "C": {1, 1}}
	if err != nil || !reflect.DeepEqual(rank.Ranges, want) || rank.JointAll.String() != "30517578125" {
		t.Fatalf("flat cohort = %+v, err %v", rank, err)
	}
	t.Logf("flat/tied ranks %+v", rank.Ranges)
	conditional := summaryFrom(t, "0", "", "", "", "")
	requireSummary(t, conditional, "0", "0", "0")
	rank, err = RankCohort(map[string]Summary{"A": a, "B": conditional}, LowerIsBetter)
	if err != nil || rank.Ranges["B"] != (RankRange{1, 1}) ||
		rank.DefinedDrawsBySystem["B"] != 2101 || rank.JointDefined.String() != "6565625" {
		t.Fatalf("conditional cohort = %+v, err %v", rank, err)
	}
	none := summaryFrom(t, "", "", "", "", "")
	if none.Pending != "no admissible builds" || none.EmptyDraws != Draws || none.CI95 != nil {
		t.Fatalf("wholly excluded layer = %+v", none)
	}
	rank, err = RankCohort(map[string]Summary{"A": a, "B": none}, LowerIsBetter)
	if err != nil || rank.Ranges != nil || !reflect.DeepEqual(rank.PendingSystems, []string{"B"}) {
		t.Fatalf("pending cohort = %+v, err %v", rank, err)
	}
}

func TestBootstrapReferenceCut(t *testing.T) {
	a := summaryFrom(t, "0", "125", "671.5", "1198.5", "1726")
	b := summaryFrom(t, "630", "635", "640", "645", "650")
	c := summaryFrom(t, "890", "895", "900", "905", "910")
	want := map[string]RankRange{"A": {1, 3}, "B": {2, 3}, "C": {1, 2}}
	rank, err := RankCohort(map[string]Summary{"A": a, "B": b, "C": c}, HigherIsBetter)
	if err != nil || !reflect.DeepEqual(rank.Ranges, want) {
		t.Fatalf("varying cohort = %+v, err %v", rank, err)
	}
	for _, row := range []struct {
		id string
		s  Summary
	}{{"A", a}, {"B", b}, {"C", c}} {
		r := rank.Ranges[row.id]
		t.Logf("bootstrap %s mean %s CI [%s, %s] rank %d–%d", row.id, row.s.Mean.RatString(),
			row.s.CI95.Lower.RatString(), row.s.CI95.Upper.RatString(), r.Best, r.Worst)
	}
}

func TestRankWeightsBeyondMachineIntegers(t *testing.T) {
	cohort := make(map[string]Summary)
	a := summaryFrom(t, "50", "50", "50", "50", "50")
	for i := range 12 {
		cohort[strconv.Itoa(i)] = a
	}
	rank, err := RankCohort(cohort, HigherIsBetter)
	if err != nil || rank.JointDefined.BitLen() <= 64 {
		t.Fatalf("joint count = %+v, err %v", rank, err)
	}
	for id, bounds := range rank.Ranges {
		if bounds != (RankRange{1, 12}) {
			t.Errorf("%s: got %+v, want [1, 12]", id, bounds)
		}
	}
}

func TestUnestimableArenaLayer(t *testing.T) {
	var histories Histories
	roster := rating.Roster{Systems: []string{"test-system", "anchor"}, SystemAnchor: "anchor", RunAnchor: "viewer/anchor/1",
		Builds: []rating.Build{{Run: "viewer/anchor/1", System: "anchor"}}}
	for i := range histories {
		run := scoreAttempt(i+1, "1000")
		histories[i] = []Attempt{run}
		roster.Builds = append(roster.Builds, rating.Build{Run: run.RunID, System: "test-system"})
	}
	cut, err := rating.Evaluate(roster, rating.Receipt{Pairs: []rating.Pair{
		{A: "viewer/anchor/1", B: "viewer/test-system/1", Tally: rating.Tally{Wins: 1, Losses: 1}},
	}}, rating.CutPolicy{})
	if err != nil || cut.Systems.Pending != "" || cut.Runs.Pending != "observed comparison graph disconnected" {
		t.Fatalf("cut = %+v, err %v", cut, err)
	}
	ledger, err := SummarizeLedger(histories)
	if err != nil {
		t.Fatal(err)
	}
	layer, err := ledger.SummarizeLayer(nil)
	if err != nil || layer.Pending == "" || layer.Mean != nil || layer.CI95 != nil {
		t.Fatalf("arena repeat layer = %+v, err %v", layer, err)
	}
	t.Logf("raw run arena layer pending: %s", cut.Runs.Pending)
}
