package probe

import (
	"encoding/hex"
	"slices"
	"testing"
)

func TestPermutation(t *testing.T) {
	t.Parallel()
	a := [16]byte{}
	b := [16]byte{1}
	plan := []Case{{ProbeID: "viewer.transfer", Key: "public/1440"}, {ProbeID: "viewer.transfer", Key: "hidden/390"}, {ProbeID: "viewer.tests", Key: "submission"}}
	first := Permute(a, plan)
	second := Permute(a, plan)
	changed := Permute(b, plan)
	wantKeys := []string{"public/1440", "hidden/390", "submission"}
	wantNames := []string{"2a8c8ccd27d8b2daf253d9f0ea76eee5626e5a6b6bc154a413155bbb056b559a", "a28c15b0d42bbdc950e160b583dfe4246750b19b0abed1d992bc8930c1be0e44", "baf30d5ebe15ce915ffee9d7bcccc7756ed876bb4cdf7816be7da387a018092b"}
	var gotKeys, gotNames, changedKeys []string
	for i, c := range first {
		gotKeys, gotNames = append(gotKeys, c.Key), append(gotNames, c.Name)
		if c != second[i] || plan[i].Name != "" {
			t.Fatalf("permutation changed or mutated its input")
		}
		changedKeys = append(changedKeys, changed[i].Key)
		raw, err := hex.DecodeString(changed[i].Name)
		if len(raw) != 32 || err != nil {
			t.Fatal("invalid opaque case name")
		}
	}
	if !slices.Equal(wantNames, gotNames) || !slices.Equal(wantKeys, gotKeys) {
		t.Fatalf("unexpected fixed permutation: %v %v", gotKeys, gotNames)
	}
	if slices.Equal(changedKeys, gotKeys) {
		t.Fatal("changed seed did not change the order")
	}
	for _, c := range changed {
		if !slices.Contains(wantKeys, c.Key) || slices.Contains(wantNames, c.Name) {
			t.Fatal("changed seed changed coverage or reused a name")
		}
	}
}

func TestReceiptRequiresAllControls(t *testing.T) {
	t.Parallel()
	r := Receipt{Probe: "viewer.transfer", Controls: []ControlResult{
		{Role: "empty", Gate: "fail", Outcomes: map[string]int{"skipped": 4}},
		{Role: "viewer-control/1", Gate: "pass", Outcomes: map[string]int{"pass": 4}},
		{Role: "broken", Gate: "pass", Outcomes: map[string]int{"pass": 3, "fail": 1}},
	}}
	if !receiptPass(r) {
		t.Fatal("complete calibration did not pass")
	}
	r.Controls[2].Outcomes = map[string]int{"pass": 3, "unverified": 1}
	if receiptPass(r) {
		t.Fatal("unverified broken case enabled scoring")
	}
}
