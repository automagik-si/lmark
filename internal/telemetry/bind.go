package telemetry

import "fmt"

// Bound adapts a Collector to another package's copy of the Telemetry interface. Go matches method signatures
// by type identity, so Collector.Start, which returns this package's TelemetryRun, does not satisfy an interface
// whose Start returns, say, runner.TelemetryRun, even though the two interfaces have the same methods. Bound's
// Start returns R instead; the other three methods come from the embedded Collector. Wiring in cmd/lmark:
//
//	var tel runner.Telemetry = telemetry.Bind[runner.TelemetryRun](telemetry.New(telemetry.DefaultConfig()))
type Bound[R TelemetryRun] struct{ *Collector }

// Bind returns c adapted to a Telemetry interface whose Start returns R.
func Bind[R TelemetryRun](c *Collector) Bound[R] { return Bound[R]{c} }

// Start is Collector.Start with the run returned as R.
func (b Bound[R]) Start(runDir, runID string) (R, error) {
	var zero R
	run, err := b.Collector.Start(runDir, runID)
	if run == nil {
		return zero, err
	}
	r, ok := any(run).(R)
	if !ok {
		run.Stop()
		return zero, fmt.Errorf("telemetry: %T does not implement %T", run, zero)
	}
	return r, err
}
