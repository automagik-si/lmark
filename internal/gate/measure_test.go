package gate

import (
	"context"
	"testing"

	"automagik.si/lmark/internal/app"
)

func TestCanceledMeasurementMarksUnstartedCases(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := verification{
		cases: []MeasurementCase{{Name: "first"}, {Name: "second"}},
		measurements: map[string]*Observation{
			"first": {Outcome: "unverified"}, "second": {Outcome: "unverified"},
		},
	}
	if err := v.runMeasurements(ctx, "", app.Config{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, result := range v.measurements {
		if result.Outcome != "unverified" || result.Reason != "measurement stopped before this case started" || result.EvidencePrefix != "" {
			t.Fatalf("unstarted case misclassified: %+v", result)
		}
	}
}
