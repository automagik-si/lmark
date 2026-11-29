package probe

import (
	"testing"

	"automagik.si/lmark/internal/verdict"
)

func TestControlFailuresAreBoundToFixtureAndSurface(t *testing.T) {
	const id = "viewer.keyboard"
	expectation := controlExpectation{
		Target: "viewer.data",
		Collateral: map[string][]controlCaseScope{
			id: {{Set: "hidden", Surface: "arena"}},
		},
	}
	report := Report{Plan: []Case{
		{ProbeID: id, Set: "hidden", Surface: "arena"},
		{ProbeID: id, Set: "hidden", Surface: "compare"},
		{ProbeID: id, Set: "public", Surface: "arena"},
	}, Rows: []Row{{Outcome: verdict.Fail}, {Outcome: verdict.Pass}, {Outcome: verdict.Pass}}}
	if !controlCasesMatch(report, id, false, expectation) {
		t.Fatal("declared hidden arena failure rejected")
	}
	for _, i := range []int{1, 2} {
		report.Rows[i].Outcome = verdict.Fail
		if controlCasesMatch(report, id, false, expectation) {
			t.Fatal("unrelated failure accepted")
		}
		report.Rows[i].Outcome = verdict.Pass
	}
	report.Rows[0].Outcome = verdict.Unverified
	if controlCasesMatch(report, id, false, expectation) {
		t.Fatal("loss of evidence accepted as an expected failure")
	}
}
