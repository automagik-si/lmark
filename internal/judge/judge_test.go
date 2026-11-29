package judge

import (
	"encoding/json"
	"slices"
	"testing"

	"automagik.si/lmark/internal/blind"
)

func TestDecisionSeven(t *testing.T) {
	plan := Plan{FamilyMap: map[string]string{"fa-release": "anthropic", "as-release": "openai", "third-release": "independent-control", "other": "other-lab"},
		Doubles: map[string]string{"fable": "rubric", "astra": "rubric"}}
	side := func(models ...string) blind.PairSide {
		s := blind.PairSide{Answers: models, AnswerVerified: true, Families: map[string]string{}}
		for _, model := range models {
			s.Families[model] = plan.FamilyMap[model]
		}
		return s
	}
	for _, c := range []struct {
		name            string
		a, b            blind.PairSide
		third           bool
		wantIndependent []string
		wantAudit       []string
		pending         bool
	}{
		{"unrelated", side("other"), side("other"), false, []string{"fable", "astra"}, nil, false},
		{"one-side", side("other"), side("fa-release"), false, []string{"astra"}, []string{"fable"}, false},
		{"same-family", side("fa-release"), side("fa-release"), false, []string{"astra"}, []string{"fable"}, false},
		{"cross-missing", side("fa-release"), side("as-release"), false, nil, []string{"fable", "astra"}, true},
		{"cross-third", side("as-release"), side("fa-release"), true, []string{"third"}, []string{"fable", "astra"}, false},
		{"fallbacks-and-related-third", side("other", "as-release"), side("fa-release", "third-release"), true, nil, []string{"fable", "astra", "third"}, true},
		{"unknown-fallback", side("fa-release", "unknown"), side("as-release"), true, nil, nil, true},
		{"attribution-unavailable", blind.PairSide{Answers: []string{"fa-release"}}, side("other"), true, nil, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			delete(plan.Doubles, "third")
			if c.third {
				plan.Doubles["third"] = "rubric"
			}
			pair := frozenPair{PairPlan: PairPlan{Audit: true}, Sides: [2]blind.PairSide{c.a, c.b}}
			seats, reason := assign(plan, pair)
			var independent, audit []string
			for _, a := range seats {
				if a.Audit {
					audit = append(audit, a.Seat.Seat)
				} else {
					independent = append(independent, a.Seat.Seat)
				}
			}
			if !slices.Equal(independent, c.wantIndependent) || !slices.Equal(audit, c.wantAudit) || (reason != "") != c.pending {
				t.Fatalf("independent %v audit %v pending %q", independent, audit, reason)
			}
		})
	}
}

func TestOrderAggregationAndMapping(t *testing.T) {
	for _, c := range []struct {
		ab, ba, normalized, choice string
		disagree                   bool
	}{
		{"A", "B", "A", "A", false}, {"B", "A", "B", "B", false}, {"tie", "tie", "tie", "tie", false},
		{"A", "A", "B", "tie", true}, {"tie", "A", "B", "tie", true}, {"A", "", "", "unverified", false},
	} {
		got := combine("item", c.ab, c.ba)
		if got.BA != c.normalized || got.Choice != c.choice || got.Disagreement != c.disagree {
			t.Fatalf("combine(%q,%q) = %+v", c.ab, c.ba, got)
		}
	}
	candidate := layer{Run: "candidate", Opponents: []opponent{{Run: "peer"}}}
	anchor := layer{Run: "anchor", Opponents: []opponent{{Run: "peer"}}}
	for _, c := range []struct{ candidate, anchor, want string }{
		{"1/4", "1/2", "500"}, {"0", "1/2", "50"}, {"1", "1/8", "2000"}, {"1/2", "0", ""},
	} {
		candidate.Mean, anchor.Mean = &c.candidate, &c.anchor
		m := mapLayer(&candidate, &anchor)
		if c.want == "" && m.Bounded != nil || c.want != "" && (m.Bounded == nil || *m.Bounded != c.want) {
			t.Fatalf("map %s/%s = %+v", c.candidate, c.anchor, m)
		}
	}
	candidate.Opponents[0].Run = "different"
	if got := mapLayer(&candidate, &anchor); got.Bounded != nil || got.Pending == "" {
		t.Fatalf("unmatched slate should stay pending: %+v", got)
	}
}

func TestResponseSchemaRejectsAmbiguousJSON(t *testing.T) {
	r := Response{Version: responseVersion, Soft: []SoftReview{}, Allegations: []Allegation{}}
	for _, item := range items {
		r.Items = append(r.Items, Item{ID: item, Choice: "unverified", Rationale: "Insufficient source.", Sides: []ItemSide{
			{Side: "A", Missing: "Source unavailable."}, {Side: "B", Missing: "Source unavailable."},
		}})
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeResponse(raw); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"version":"judge-response/1",` + string(raw[1:]),
		`{"unknown":true,` + string(raw[1:]),
		string(raw) + `{}`,
		`{"version":"judge-response/1","items":[],"soft_reviews":[],"grader_allegations":[]}`,
	} {
		if _, err := decodeResponse([]byte(body)); err == nil {
			t.Fatalf("accepted ambiguous or invalid JSON %s", body)
		}
	}
}

func TestOnlyIndependentAllegationsQuarantineBeforeVerification(t *testing.T) {
	pair := frozenPair{PairPlan: PairPlan{Package: "pair", Runs: [2]string{"first", "second"}}}
	record := attempt{
		Start: attemptStart{Assignment: assignment{Audit: true}, Order: "BA"},
		End:   &attemptEnd{Checks: []EvidenceCheck{{Side: "B", Source: &blind.Citation{Revision: "revision", Path: "viewer.js", First: 5, Last: 5}}}},
	}
	l := &ledger{byPair: map[string][]attempt{pair.Package: {record}}}
	if hasUnresolved(l, pair, nil) {
		t.Fatal("an excluded judge changed scoring eligibility before verification")
	}
	l.byPair[pair.Package][0].Start.Assignment.Audit = false
	if !hasUnresolved(l, pair, nil) {
		t.Fatal("checked independent allegation did not quarantine the pair")
	}
	decisions := []adjudication{{Run: "first", Location: blind.ReviewLocation{Citation: blind.Citation{Revision: "revision", Path: "viewer.js", First: 5, Last: 5}},
		Review: Review{Disposition: "innocent_quote"}}}
	if hasUnresolved(l, pair, decisions) {
		t.Fatal("a matching private reviewer decision did not clear the allegation")
	}
}
