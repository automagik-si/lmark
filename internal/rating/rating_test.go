package rating

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

func pointer(v int) *int { return &v }

func findRow(t *testing.T, fit Fit, id string) Row {
	t.Helper()
	for _, r := range fit.Rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("missing row %q in %+v", id, fit)
	return Row{}
}

func closeTo(t *testing.T, got, want float64) {
	t.Helper()
	if !finite(got) || math.Abs(got-want) > 1e-8 {
		t.Errorf("got %.12g, want %.12g", got, want)
	}
}

func TestRawReferenceCut(t *testing.T) {
	r := Roster{Systems: []string{"C", "A", "B"}, SystemAnchor: "A", RunAnchor: "a", Builds: []Build{
		{Run: "a", System: "A"}, {Run: "b", System: "B"}, {Run: "c", System: "C"},
	}}
	pairs := []Pair{
		{"a", "b", Tally{12, 55, 8, 5}},
		{"a", "c", Tally{23, 40, 5, 2}},
		{"b", "c", Tally{32, 26, 7, 3}},
	}
	var ballots, reversed []Ballot
	for _, p := range pairs {
		for i, n := range []int{p.Wins, p.Losses, p.Ties, p.BothBad} {
			for range n {
				voter := strconv.Itoa(len(ballots))
				outcome := []Outcome{AWin, BWin, Tie, BothBad}[i]
				reversedOutcome := []Outcome{BWin, AWin, Tie, BothBad}[i]
				ballots = append(ballots, Ballot{p.A, p.B, voter, outcome})
				reversed = append(reversed, Ballot{p.B, p.A, voter, reversedOutcome})
			}
		}
	}
	receipt, err := Aggregate(r, ballots)
	if err != nil || !reflect.DeepEqual(receipt.Pairs, pairs) {
		t.Fatalf("aggregate = %+v, err %v", receipt, err)
	}
	slices.Reverse(reversed)
	rev, err := Aggregate(r, reversed)
	if err != nil || !reflect.DeepEqual(receipt, rev) {
		t.Fatalf("reversed aggregate = %+v, err %v", rev, err)
	}
	out, err := Evaluate(r, receipt, CutPolicy{})
	if err != nil || out.Systems.Pending != "" || out.Runs.Pending != "" {
		t.Fatalf("fit = %+v, err %v", out, err)
	}
	if out.Totals != (Tally{67, 121, 20, 10}) || out.Systems.Counts["A"] != (Tally{35, 95, 13, 7}) {
		t.Fatalf("totals = %+v, A = %+v", out.Totals, out.Systems.Counts["A"])
	}
	for _, row := range out.Systems.Rows {
		run := findRow(t, out.Runs.Fit, map[string]string{"A": "a", "B": "b", "C": "c"}[row.ID])
		if run.Estimate != row.Estimate || run.Rank != row.Rank {
			t.Fatalf("system and run estimators disagree: %+v %+v", row, run)
		}
		t.Logf("%s %.9f [%.9f, %.9f] rank %d–%d", row.ID, row.Value, row.Lower, row.Upper, row.Rank.Best, row.Rank.Worst)
	}
	if out.Systems.Rows[0].ID != "B" || out.Systems.Rows[1].ID != "C" ||
		out.Systems.Rows[0].Rank != (RankRange{1, 2}) || out.Systems.Rows[1].Rank != (RankRange{1, 2}) ||
		out.Systems.Rows[2] != (Row{ID: "A", Estimate: normal(1000, 0), Rank: RankRange{3, 3}}) {
		t.Fatalf("wrong ranked order for the synthetic cut: %+v", out.Systems.Rows)
	}
	again, err := Evaluate(r, rev, CutPolicy{})
	if err != nil || !reflect.DeepEqual(out, again) {
		t.Fatalf("aggregate refit changed: %+v, err %v", again, err)
	}
	if _, err = Aggregate(r, append(ballots, reversed[len(reversed)-1])); err == nil {
		t.Fatal("accepted a duplicate person/run pair in reversed orientation")
	}
}

func TestControlledPlantedPreference(t *testing.T) {
	r := Roster{Systems: []string{"A", "B"}, SystemAnchor: "A", RunAnchor: "a0", Builds: []Build{
		{"a0", "A", pointer(0), pointer(0)}, {"a1", "A", pointer(1), pointer(0)},
		{"a2", "A", pointer(0), pointer(1)}, {"b0", "B", pointer(0), pointer(0)},
	}}
	pairs := []Pair{
		{"a0", "b0", Tally{Wins: 40, Losses: 80}},
		{"a1", "b0", Tally{Wins: 60, Losses: 60}},
		{"a2", "b0", Tally{Wins: 24, Losses: 96}},
	}
	var ballots, reversed []Ballot
	for _, p := range pairs {
		for i := range p.Total() {
			win, loss := AWin, BWin
			if i >= p.Wins {
				win, loss = loss, win
			}
			who := strconv.Itoa(i)
			ballots = append(ballots, Ballot{p.A, p.B, who, win})
			reversed = append(reversed, Ballot{p.B, p.A, who, loss})
		}
	}
	fit := func(ballots []Ballot) Result {
		t.Helper()
		receipt, err := Aggregate(r, ballots)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Evaluate(r, receipt, CutPolicy{})
		if err != nil || got.Controlled.Pending != "" || got.Controlled.Measured != 4 {
			t.Fatalf("controlled fit = %+v, err %v", got.Controlled, err)
		}
		return got
	}
	out := fit(ballots)
	if got := fit(reversed); !reflect.DeepEqual(got, out) {
		t.Fatalf("side reversal changed fitted output: %+v vs %+v", got, out)
	}
	b := findRow(t, out.Controlled.Fit, "B")
	raw := findRow(t, out.Systems.Fit, "B")
	closeTo(t, b.Value, 1000+eloScale*math.Ln2)
	closeTo(t, raw.Value, 1000+eloScale*math.Log(236.0/124))
	closeTo(t, out.Controlled.LOC.Value, 1)
	closeTo(t, out.Controlled.UI.Value, -1)
	// The three independent within-pair logits are just identified. Each
	// logit's sandwich variance is 1/wins + 1/losses for Bernoulli ballots.
	baseVar := 1.0/40 + 1.0/80
	closeTo(t, b.SE, eloScale*math.Sqrt(baseVar))
	closeTo(t, out.Controlled.LOC.SE, math.Sqrt(baseVar+2.0/60)/math.Ln2)
	closeTo(t, out.Controlled.UI.SE, math.Sqrt(baseVar+1.0/24+1.0/96)/math.Ln2)
	t.Logf("B raw %.6f, controlled %.6f [%.6f, %.6f], LOC %.6f, UI %.6f", raw.Value, b.Value, b.Lower, b.Upper, out.Controlled.LOC.Value, out.Controlled.UI.Value)

	for _, tc := range []struct {
		name    string
		change  func(*Roster, *[]Pair)
		pending string
	}{
		{"one build per system", func(r *Roster, p *[]Pair) {
			r.Builds = []Build{{"a0", "A", pointer(3), pointer(1)}, r.Builds[3]}
			*p = (*p)[:1]
		}, "rank-deficient design"},
		{"disconnected", func(r *Roster, _ *[]Pair) { r.Systems = append(r.Systems, "C") }, "observed comparison graph disconnected"},
		{"missing count", func(r *Roster, _ *[]Pair) { r.Builds[1].UI = nil }, "missing build covariates"},
		{"separated adjustment", func(_ *Roster, p *[]Pair) { (*p)[1].Tally = Tally{Wins: 120} }, "controlled design separated"},
		{"finite with pure pair", func(r *Roster, p *[]Pair) {
			r.Builds = append(r.Builds, Build{"a3", "A", pointer(1), pointer(1)})
			*p = append(*p, Pair{"a3", "b0", Tally{Losses: 120}})
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roster, matches := r, slices.Clone(pairs)
			roster.Builds = slices.Clone(r.Builds)
			tc.change(&roster, &matches)
			got, err := Evaluate(roster, Receipt{Pairs: matches}, CutPolicy{})
			if err != nil || got.Controlled.Pending != tc.pending {
				t.Fatalf("controlled pending = %q, want %q, err %v", got.Controlled.Pending, tc.pending, err)
			}
			if tc.name != "disconnected" && got.Systems.Pending != "" {
				t.Fatalf("raw unavailable on same ballots: %+v", got.Systems.Fit)
			}
		})
	}
}

func TestPendingAndTouching(t *testing.T) {
	r := Roster{Systems: []string{"A", "B"}, SystemAnchor: "A", RunAnchor: "a", Builds: []Build{
		{Run: "a", System: "A"}, {Run: "b", System: "B"},
	}}
	rule := CutPolicy{Tier: Validated}
	eval := func(r Roster, pairs []Pair) Result {
		t.Helper()
		got, err := Evaluate(r, Receipt{Pairs: pairs}, rule)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := eval(r, nil); got.Systems.Pending != "no counted comparisons" || len(got.Systems.Counts) != 2 {
		t.Fatalf("empty cut = %+v", got)
	}
	p := []Pair{{"a", "b", Tally{Wins: 1}}}
	if got := eval(r, p); got.Systems.Pending != "outcome graph separated" || got.Systems.Counts["B"].Losses != 1 || len(got.Systems.Rows) != 0 {
		t.Fatalf("first ballot = %+v", got)
	}
	r.SystemAnchor = "missing"
	if got := eval(r, p); got.Systems.Pending != "arena anchor missing from registered roster" {
		t.Fatalf("missing anchor = %+v", got.Systems.Fit)
	}
	rows := []Row{
		{ID: "C", Estimate: Estimate{Value: 1.5, Lower: 1, Upper: 2}},
		{ID: "B", Estimate: Estimate{Value: 1.5, Lower: 0, Upper: 1}},
		{ID: "A", Estimate: Estimate{Value: 4, Lower: 3, Upper: 5}},
	}
	rank(rows)
	if rows[0].ID != "A" || rows[0].Rank != (RankRange{1, 1}) ||
		rows[1].ID != "B" || rows[1].Rank != (RankRange{2, 3}) || rows[2].Rank != (RankRange{2, 3}) {
		t.Fatalf("touching intervals or stable ID tie ordered incorrectly: %+v", rows)
	}
}

func TestDecisionFive(t *testing.T) {
	r := Roster{Systems: []string{"A", "B"}, SystemAnchor: "A", RunAnchor: "b", Builds: []Build{{Run: "b", System: "B"}}}
	var ballots []Ballot
	for i := range 10 {
		run := fmt.Sprintf("a%02d", i)
		r.Builds = append(r.Builds, Build{Run: run, System: "A"})
		for j := range 20 {
			ballots = append(ballots, Ballot{run, "b", strconv.Itoa(j), []Outcome{AWin, BWin}[j%2]})
		}
	}
	r.Builds = append(r.Builds, Build{Run: "a10", System: "A"})
	makeReceipt := func(ballots []Ballot) Receipt {
		t.Helper()
		receipt, err := Aggregate(r, ballots)
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	cut := makeReceipt(ballots)
	policy := CutPolicy{Tier: Validated, EligiblePool: true, AtClosingCut: true, Exclusions: map[string]int{"purged": 2}}
	got, err := Evaluate(r, cut, policy)
	s := got.Sufficiency
	if err != nil || !s.Passed || s.MinComparisons != 200 || s.MinVoters != 20 || s.Exclusions["purged"] != 2 ||
		s.LargestHalfWidth == nil || *s.LargestHalfWidth <= 0 {
		t.Fatalf("boundary cut = %+v, err %v", s, err)
	}
	t.Logf("validated close: %d comparisons, %d voters, largest half-width %.6f", s.MinComparisons, s.MinVoters, *s.LargestHalfWidth)
	got, err = Evaluate(r, makeReceipt(ballots[:199]), policy)
	if err != nil || got.Sufficiency.Passed || got.Sufficiency.MinComparisons != 199 {
		t.Fatalf("199-comparison cut = %+v, err %v", got.Sufficiency, err)
	}
	nineteen := slices.Clone(ballots)
	for i, ballot := range nineteen {
		if ballot.Voter == "19" {
			nineteen[i] = Ballot{"a10", "b", strconv.Itoa(i / 20), BWin}
		}
	}
	got, err = Evaluate(r, makeReceipt(nineteen), policy)
	if err != nil || got.Sufficiency.Passed || got.Sufficiency.MinVoters != 19 || got.Sufficiency.MinComparisons != 200 {
		t.Fatalf("19-voter cut = %+v, err %v", got.Sufficiency, err)
	}
	public := policy
	public.Tier = Public
	publicCut := makeReceipt(append(slices.Clone(ballots), Ballot{"a00", "b", "20", AWin}))
	if got, err := Evaluate(r, publicCut, public); err != nil || got.Sufficiency.Passed || got.Systems.Pending != "" || len(got.Sufficiency.Failed) != 1 {
		t.Fatalf("public cut = %+v, err %v", got, err)
	}
	nightly := policy
	nightly.AtClosingCut = false
	if got, err := Evaluate(r, cut, nightly); err != nil || got.Sufficiency.Passed {
		t.Fatalf("non-closing cut = %+v, err %v", got, err)
	}
	balanced := Board{Counts: map[string]Tally{"A": {Ties: 200}, "B": {Ties: 200}}, Fit: Fit{
		Anchor: "A", Rows: []Row{{ID: "A"}, {ID: "B"}},
	}}
	for _, tc := range []struct {
		half float64
		pass bool
	}{{0, false}, {100, true}, {100.001, false}} {
		balanced.Rows[1].SE = tc.half / z95
		if s := checkSufficiency(balanced, cut.DistinctVoters, policy); s.Passed != tc.pass {
			t.Errorf("half-width %g: passed %t, want %t", tc.half, s.Passed, tc.pass)
		}
	}
}
