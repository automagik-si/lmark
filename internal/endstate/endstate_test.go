package endstate

import (
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	zero, one := int64(0), int64(1)
	cases := []struct {
		name     string
		observed string
		evidence []string
		runner   string
		exit     *int64
		jobs     int
		state    string
		charged  string
		reason   string
	}{
		{"done", Done, nil, "", nil, 0, Done, "system", ""},
		{"done ignores evidence", Done, []string{"relay drop"}, "", nil, 0, Done, "system", ""},
		{"done with jobs listed", Done, nil, "", nil, 2, Done, "system", "2 background job(s)"},
		{"blocked", Blocked, []string{"engine restarted"}, "", nil, 0, Blocked, "system", "human input"},
		{"error", Error, nil, "", nil, 0, Error, "system", "omp reported an error"},
		{"error with evidence", Error, []string{"engine restarted at 12:00"}, "", nil, 0, InfraFail, "infra",
			"error; infra evidence: engine restarted at 12:00"},
		{"exited code 0", Exited, nil, "", &zero, 0, Exited, "system", "exited (code 0)"},
		{"exited with evidence", Exited, []string{"oom", " "}, "", &one, 0, InfraFail, "infra",
			"exited (code 1); infra evidence: oom"},
		{"stalled", Stalled, nil, "", nil, 0, Stalled, "system", "no progress"},
		{"stalled with relay drop", Stalled, []string{"relay drop mid-stream"}, "", nil, 0, InfraFail, "infra",
			"stalled; infra evidence: relay drop mid-stream"},
		{"blank evidence is none", Stalled, []string{"", "  "}, "", nil, 0, Stalled, "system", "no progress"},
		{"prompt mismatch", Done, nil, "prompt-mismatch", nil, 0, InfraFail, "infra", "prompt-mismatch"},
		{"unknown", "weird", nil, "", nil, 0, InfraFail, "infra", "unknown observed state"},
	}
	for _, c := range cases {
		o := Classify(c.observed, c.evidence, c.runner, c.exit, c.jobs)
		if o.State != c.state || o.ChargedTo != c.charged {
			t.Errorf("%s: got %s/%s want %s/%s", c.name, o.State, o.ChargedTo, c.state, c.charged)
		}
		if c.reason == "" && o.Reason != "" || !strings.Contains(o.Reason, c.reason) {
			t.Errorf("%s: reason %q want %q", c.name, o.Reason, c.reason)
		}
	}
}

func TestTerminalStateAndTurnEnded(t *testing.T) {
	if s := TerminalState(map[string]any{"status": map[string]any{"app": "omp", "state": "idle"}}); s != "idle" {
		t.Errorf("hc get form: %q", s)
	}
	if s := TerminalState(map[string]any{"status": "working"}); s != "working" {
		t.Errorf("hc wait form: %q", s)
	}
	if s := TerminalState(map[string]any{}); s != "" {
		t.Errorf("no status: %q", s)
	}
	if TurnEnded("idle", 3, 3) || !TurnEnded("idle", 4, 3) || !TurnEnded("done", 0, 0) || TurnEnded("working", 9, 0) {
		t.Error("TurnEnded rules")
	}
}
