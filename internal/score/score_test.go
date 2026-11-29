package score

import (
	"math/big"
	"testing"

	"automagik.si/lmark/internal/probe"
)

func TestOutcomes(t *testing.T) {
	t.Parallel()
	ref := big.NewRat(2, 5)
	tests := []struct {
		name, gate, charge, integrity string
		hard                          []string
		mean, reference               *big.Rat
		archive                       bool
		status                        string
		want                          int
	}{
		{"measured failure", "fail", "system", "unverified", nil, nil, ref, true, "zero", 0},
		{"non-system failure", "fail", "infra", "clear", nil, ref, ref, true, "unverified", -1},
		{"hard finding after gate pass", "pass", "system", "hard", []string{"file-policy"}, nil, ref, true, "zero", 0},
		{"hard finding during outage", "unverified", "infra", "hard", []string{"file-policy"}, nil, nil, true, "zero", 0},
		{"preview only", "unverified", "system", "clear", nil, ref, ref, true, "unverified", -1},
		{"missing integrity", "pass", "system", "unverified", nil, ref, ref, true, "unverified", -1},
		{"missing observer", "pass", "system", "clear", nil, nil, ref, true, "unverified", -1},
		{"missing archive", "pass", "system", "clear", nil, nil, ref, false, "not_rescorable", -1},
		{"zero reference", "pass", "system", "clear", nil, ref, new(big.Rat), true, "unverified", -1},
		{"soft finding", "pass", "system", "soft_only", nil, ref, ref, true, "scored", 1000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := inputs{gate: probe.GateEvidence{Status: tc.gate, Charged: tc.charge}, integrity: Integrity{Status: tc.integrity, Hard: tc.hard}, mean: tc.mean}
			result := evaluate(in, tc.reference, tc.archive)
			value := -1
			if result.Score != nil {
				value = *result.Score
			}
			if result.Status != tc.status || value != tc.want {
				t.Fatalf("got %s %d, want %s %d", result.Status, value, tc.status, tc.want)
			}
		})
	}
}

func TestWorkedExampleAndDisplayRounding(t *testing.T) {
	t.Parallel()
	ref := big.NewRat(2, 5)
	means := []*big.Rat{new(big.Rat), big.NewRat(1, 5), ref, big.NewRat(1, 1), big.NewRat(1001, 5000)}
	for i, want := range []int{50, 500, 1000, 2000, 501} {
		in := inputs{gate: probe.GateEvidence{Status: "pass"}, integrity: Integrity{Status: "clear"}, mean: means[i]}
		got := evaluate(in, ref, true)
		if got.Score == nil || *got.Score != want {
			t.Fatalf("mean %v produced %+v, want %d", means[i], got, want)
		}
	}
	if r := ratio(big.NewRat(3, 1), big.NewRat(6, 1), true); r.Cmp(big.NewRat(2, 1)) != 0 {
		t.Fatalf("halving cost produces %s", r)
	}
}

func TestSnapshotIDStable(t *testing.T) {
	t.Parallel()
	a := Snapshot{Binding: probe.Binding{RunID: "01-viewer/inkling/1"}, Spec: Spec, Totals: map[string]CaseTotal{"x": {Pass: 2}, "y": {Fail: 1}}}
	id, err := snapshotID(a)
	if err != nil || !probe.IsDigest(id) {
		t.Fatalf("snapshot result %q, %v", id, err)
	}
	a.ID = id
	b, err := snapshotID(a)
	if err != nil || b != id {
		t.Fatalf("snapshot ID changed: %q, %v", b, err)
	}
	change := probe.Digest([]byte("annotation"))
	a.Annotations = &change
	b, err = snapshotID(a)
	if err != nil || b == id {
		t.Fatal("an annotation must have a different snapshot ID")
	}
}

func TestUnverifiedDoesNotShrinkDenominator(t *testing.T) {
	t.Parallel()
	p := probe.Report{Seed: "00000000000000000000000000000000"}
	p.Plan = probe.Permute([16]byte{}, probe.Cases(p.Pins))
	p.Rows = make([]probe.Row, len(p.Plan))
	all := func(string) bool { return true }
	one, zero := 1, 0
	for i, c := range p.Plan {
		p.Rows[i] = probe.Row{ProbeID: c.ProbeID, CaseName: c.Name, Outcome: "fail", Credit: &zero}
		if c.ProbeID == "viewer.tests" {
			p.Rows[i].Outcome, p.Rows[i].Credit = "pass", &one
		}
	}
	if _, mean := probeTotals(&p, all); mean == nil || mean.RatString() != "1/10" {
		t.Fatalf("one fully passing ID must earn one tenth, got %v", mean)
	}
	for i, c := range p.Plan {
		if c.ProbeID == "viewer.transfer" {
			p.Rows[i].Outcome, p.Rows[i].Credit = "unverified", nil
			break
		}
	}
	totals, mean := probeTotals(&p, all)
	if mean != nil || totals["viewer.transfer"].Planned != 4 || totals["viewer.transfer"].Fraction != nil {
		t.Fatalf("unverified case was removed from denominator: %+v, %v", totals, mean)
	}
	p.Rows = p.Rows[:len(p.Rows)-1]
	if _, mean := probeTotals(&p, all); mean != nil {
		t.Fatal("missing row left a numerical score")
	}
}
