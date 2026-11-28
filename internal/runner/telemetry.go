package runner

import (
	"encoding/json"
	"time"

	"automagik.si/lmark/internal/schema"
)

// Telemetry is the process and serving telemetry of RFC-0006, built in internal/telemetry by the telemetry worker.
// The runner calls it; NoopTelemetry stands in until the lead wires the real one in cmd/lmark.
type Telemetry interface {
	Baseline(runDir string) error                                                        // start of prepare: ~60 s idle card power, before any warm-up call
	Start(runDir, runID string) (TelemetryRun, error)                                    // right before prompt delivery
	InfraEvidence(runDir string, tEnd time.Time, window time.Duration) ([]string, error) // for end-state charging (120 s)
	Summarize(runDir string, t0, tEnd time.Time, sessionPaths []string) (block json.RawMessage, missing json.RawMessage, err error)
}

// TelemetryRun is one run's collectors.
type TelemetryRun interface {
	Progress() map[string]*int64 // monotonic counters for the watchdog; nil values allowed
	Stop() error                 // right after t_end
}

// NoopTelemetry fills the telemetry block with nulls and "telemetry not wired" missing entries.
type NoopTelemetry struct{}

type noopRun struct{}

func (noopRun) Progress() map[string]*int64 { return nil }
func (noopRun) Stop() error                 { return nil }

// NoopReason is the missing reason NoopTelemetry gives.
const NoopReason = "telemetry not wired"

func (NoopTelemetry) Baseline(string) error                      { return nil }
func (NoopTelemetry) Start(string, string) (TelemetryRun, error) { return noopRun{}, nil }
func (NoopTelemetry) InfraEvidence(string, time.Time, time.Duration) ([]string, error) {
	return nil, nil
}

// Summarize returns a block with every RFC-0006 field null.
func (NoopTelemetry) Summarize(string, time.Time, time.Time, []string) (json.RawMessage, json.RawMessage, error) {
	block, missing := NullTelemetry(NoopReason)
	b, _ := json.Marshal(block)
	m, _ := json.Marshal(missing)
	return b, m, nil
}

// NullTelemetry is a telemetry block with every field null, and its missing entries.
func NullTelemetry(reason string) (map[string]any, []any) {
	block := map[string]any{}
	var missing []any
	for _, k := range schema.TelemetryKeys {
		block[k] = nil
		missing = append(missing, map[string]any{"field": "telemetry." + k, "reason": reason})
	}
	return block, missing
}
