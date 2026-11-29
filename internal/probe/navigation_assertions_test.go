package probe

import "testing"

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
