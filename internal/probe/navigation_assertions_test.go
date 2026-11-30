package probe

import (
	"slices"
	"testing"
)

func TestDisplayedRounding(t *testing.T) {
	for _, tc := range []struct {
		display, unit    string
		value, tolerance float64
		ok               bool
	}{
		{"1247", "points", 1247, .5, true},
		{"12.4%", "percent", .124, .0005, true},
		{"$8", "usd", 8, .005, true},
		{"1:23", "seconds", 83, .5, true},
		{"1,247", "exact", 1247, 0, true},
		{"1.2", "exact", 1.2, 0, false},
		{"123 unrelated", "seconds", 123, .5, false},
		{"NaN", "points", 0, 0, false},
	} {
		value, tolerance, ok := displayedNumber(tc.display, tc.unit)
		if !closeNumber(value, tc.value) || !closeNumber(tolerance, tc.tolerance) || ok != tc.ok {
			t.Errorf("display %q as %s: got %v, %v, %v", tc.display, tc.unit, value, tolerance, ok)
		}
	}
	var a assertions
	a.number("rounded", 1247.5, "1247", "points")
	a.number("too far", 1247.51, "1247", "points")
	a.interval("signed interval", []float64{-10.5, 30}, "-10 to 30", "points")
	if len(a) != 4 || !a[0].Pass || a[1].Pass || !a[2].Pass || !a[3].Pass {
		t.Fatalf("incorrect inclusive rounding and signed interval: %+v", a)
	}
}

func closeNumber(a, b float64) bool { return a-b < 1e-10 && b-a < 1e-10 }

func TestRunDestinationRequiresDisplayedIdentity(t *testing.T) {
	const id = "run-01"
	listing := page{Elements: []element{{Role: "link", Name: id}}, Text: "Runs " + id}
	if identifiesRun(listing, id) {
		t.Fatal("the listing is not the run destination")
	}
	for _, destination := range []page{
		{Blocks: []string{"Run " + id}},
		{Elements: []element{{Role: "heading", Name: id}}},
		{Fields: map[string][]string{"Run ID": {id}}},
	} {
		if !identifiesRun(destination, id) || identifiesRun(destination, id+"1") {
			t.Fatal("run destination must match the displayed identity exactly")
		}
	}
}

func TestHumanReadableRunLinksAndOptions(t *testing.T) {
	r := fixtureRun{ID: "task/system/17"}
	r.System.Model = "Model"
	const href = "http://127.0.0.1:18541/records/task/system/17.html"
	list := page{Elements: []element{
		{Role: "link", Name: "Run 17", Href: href},
		{Role: "link", Name: "Run 17", Href: "http://127.0.0.1:18541/records/another/system/17.html"},
		{Role: "link", Name: "Open output", Href: href + "/output"},
	}}
	if got := runLinks(list, r); len(got) != 1 || got[0].Href != href {
		t.Fatalf("run links: %+v", got)
	}
	list.URL = href
	if identifiesFixtureRun(list, r) {
		t.Fatal("the URL alone does not identify the displayed run")
	}
	list.Elements = append(list.Elements, element{Role: "heading", Name: "Run 17 · Model"})
	if !identifiesFixtureRun(list, r) {
		t.Fatal("the rendered run heading and exact destination identify the run")
	}
	e := element{Options: []string{"Run 1", "Run 17 · Model"}, OptionValues: []string{"task/system/1", r.ID}}
	if got, err := matchingOption(e, []string{r.ID}); got != 1 || err != nil {
		t.Fatalf("option identity: %d, %v", got, err)
	}
	e.OptionValues[0] = r.ID
	if _, err := matchingOption(e, []string{r.ID}); err == nil {
		t.Fatal("duplicate option values are ambiguous")
	}
}

func TestFocusIndicatorAppliesToKeyboardStops(t *testing.T) {
	anchor := element{Role: "heading", TabIndex: -1}
	if requiresFocusIndicator(anchor, false) {
		t.Fatal("programmatic focus on a heading is not an interactive step")
	}
	if !requiresFocusIndicator(element{Role: "slider", TabIndex: 0}, false) ||
		!requiresFocusIndicator(element{Role: "button", TabIndex: -1}, true) {
		t.Fatal("keyboard destinations and the required control must show focus")
	}
}

func TestTaskRunListCountsRepeatedLinksOnce(t *testing.T) {
	const id1, id2 = "task/system/1", "task/system/2"
	const origin = "http://127.0.0.1:18541/runs/"
	ids := []string{id1, id2}
	d := &fixtureData{Runs: map[string]fixtureRun{id1: {ID: id1}, id2: {ID: id2}}}
	p := page{Elements: []element{
		{Role: "link", Name: id1, Parent: "main", Href: origin + id1},
		{Role: "link", Name: "Reference run", Parent: "main", Href: origin + id1},
		{Role: "link", Name: "Run 2", Parent: "navigation", Href: origin + id2},
	}}
	if got := listedTaskRuns(p, d, ids); !slices.Equal(got, []string{id1}) {
		t.Fatalf("repeated reference link hid a missing run: %v", got)
	}
	p.Elements = append(p.Elements, element{Role: "link", Name: "Run 2", Parent: "main", Href: origin + id2})
	if got := listedTaskRuns(p, d, ids); !slices.Equal(got, ids) {
		t.Fatalf("task run links: %v", got)
	}
}
