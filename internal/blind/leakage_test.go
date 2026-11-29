package blind

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"automagik.si/lmark/internal/probe"
)

func TestLeakageFrozenDrawsAndDecision(t *testing.T) {
	pin := probe.Digest([]byte("synthetic calibration pin"))
	plan := CohortPlan{Version: "blind-cohort/1", Task: "01-viewer", TaskVersion: pin, Starter: pin,
		Policy: pin, Request: pin, View: View, Recipient: "private-double", Paired: true, Seed: strings.Repeat("33", 32),
		GuessPrompt: "Guess one system for the selected side.", DecisionRule: DecisionRule,
		Judges: []JudgePin{{ID: ChanceDouble, Seed: strings.Repeat("22", 32)},
			{ID: MarkerDouble, Markers: map[string]string{"alpha": "synthetic violet marker", "beta": "synthetic amber marker"}}}}
	for _, system := range []string{"alpha", "beta"} {
		s := System{ID: system}
		for i := 1; i <= 140; i++ {
			id := fmt.Sprintf("01-viewer/%s/%d", system, i)
			s.Builds = append(s.Builds, Build{id, probe.Digest([]byte(id))})
		}
		plan.Systems = append(plan.Systems, s)
	}
	cohort, err := freeze(plan)
	if err != nil {
		t.Fatal(err)
	}
	again, err := freeze(plan)
	if err != nil || !same(cohort, again) {
		t.Fatal("draws were not deterministic", err)
	}
	seen := map[Build]bool{}
	sides := map[string]int{}
	companionsFromSameSystem := 0
	for _, draw := range cohort.Draws {
		if draw.Companion == nil || seen[draw.Target] || seen[*draw.Companion] || draw.Target == *draw.Companion ||
			len(draw.Candidates) != 2 {
			t.Fatal("trial repeated a build or lost a candidate")
		}
		seen[draw.Target], seen[*draw.Companion] = true, true
		sides[draw.Side]++
		if strings.Contains(draw.Companion.Run, "/"+draw.Truth+"/") {
			companionsFromSameSystem++
		}
	}
	if len(seen) != 200 || sides["A"] != 50 || sides["B"] != 50 ||
		companionsFromSameSystem == 0 || companionsFromSameSystem == TrialCount {
		t.Fatal("target sides or companion draws are constrained")
	}
	input := PackageSet{Version: "blind-trial-packages/1", Cohort: pin, Packages: make([]string, TrialCount)}
	load := func(_ context.Context, draw Draw, _ string) (trialInput, error) {
		// Both side fields carry cues. Only the registered target side counts.
		other := "alpha"
		if draw.Truth == other {
			other = "beta"
		}
		otherSide := "A"
		if draw.Side == otherSide {
			otherSide = "B"
		}
		data := func(side, system string) sideText {
			return sideText{Side: side, Source: []sourceFile{{Path: "app.js",
				Lines: []numberedLine{{1, "// " + plan.Judges[1].Markers[system] + "\n"}}}}}
		}
		body, err := json.Marshal(request{Sides: []sideText{data(otherSide, other), data(draw.Side, draw.Truth)}})
		return trialInput{body: body, receipt: probe.Digest(body)}, err
	}
	decision, err := evaluate(t.Context(), input, cohort, load)
	if err != nil || len(decision.Cells) != 2 {
		t.Fatal("decision missing", err)
	}
	chance, leaked := decision.Cells[0], decision.Cells[1]
	t.Logf("chance %d/%d, upper %.6f, p %.6f, pass %t, matrix %v", chance.Correct, chance.Valid, chance.Upper95, chance.PValue, chance.Pass, chance.Confusion)
	t.Logf("marker %d/%d, upper %.6f, p %.8g, hold %t, matrix %v", leaked.Correct, leaked.Valid, leaked.Upper95, leaked.PValue, decision.Hold, leaked.Confusion)
	if !chance.Pass || leaked.Pass || leaked.Correct != 100 || leaked.Valid != 100 || !leaked.Explicit || !decision.Hold ||
		decision.Repair == "" || len(decision.Receipts) != 100 {
		t.Fatal("expected the chance control to pass and the planted marker to hold the view")
	}
	incomplete, err := evaluate(t.Context(), input, cohort, func(ctx context.Context, d Draw, pin string) (trialInput, error) {
		if d.Number == 1 {
			return trialInput{}, errors.New("missing body")
		}
		return load(ctx, d, pin)
	})
	if err != nil || !incomplete.Hold || incomplete.Cells[0].Valid != 99 || incomplete.Cells[0].Pass {
		t.Fatal("a 99-trial pilot must not pass", err)
	}
	if base := os.Getenv("LMARK_BLIND_REHEARSAL"); base != "" {
		root, err := os.OpenRoot(base)
		must(t, err)
		defer root.Close()
		store := &probe.Store{Root: root, Path: base}
		cohortPin, err := store.Put(cohorts, cohort)
		must(t, err)
		decision.Cohort, incomplete.Cohort = cohortPin, cohortPin
		holdPin, err := store.Put(decisions, decision)
		must(t, err)
		_, err = store.Put(decisions, incomplete)
		must(t, err)
		t.Logf("private synthetic cohort %s and hold decision %s", cohortPin, holdPin)
	}
	plan.Systems[0].Builds = plan.Systems[0].Builds[:1]
	if _, err := freeze(plan); err == nil {
		t.Fatal("insufficient independent reserves must fail without redrawing")
	}
	if got := upper95(50, 100); math.Abs(got-0.5863782854) > 1e-8 {
		t.Fatalf("50/100 exact upper limit = %.12f", got)
	}
	if got := binomialRange(100, 50, 100, 0.5); math.Abs(got-0.5397946187) > 1e-8 {
		t.Fatalf("50/100 exact upper-tail p = %.12f", got)
	}
}
