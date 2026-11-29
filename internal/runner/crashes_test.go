package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"automagik.si/lmark/internal/hc"
	"automagik.si/lmark/internal/telemetry"
)

func TestCollectCrashes(t *testing.T) {
	for _, tc := range []struct {
		name, relayStop, childStatus, before string
		exitCode                             int
		failedUnit, noEngine                 bool
		want                                 int64
		missing                              string
	}{
		{name: "covered orderly stop", relayStop: "SIGTERM", before: "live", childStatus: "{\"exit-code\":143}", exitCode: 143},
		{name: "omp exit", relayStop: "SIGTERM", before: "finished", childStatus: "{\"exit-code\":139}", exitCode: 139, want: 1},
		{name: "relay exit", relayStop: "already exited", before: "live", childStatus: "{\"exit-code\":143}", exitCode: 143, want: 1},
		{name: "failed unit", relayStop: "SIGTERM", before: "live", childStatus: "{\"exit-code\":143}", exitCode: 143, failedUnit: true, want: 1},
		{name: "jail exit with unobserved omp exit", relayStop: "SIGTERM", before: "finished", exitCode: 1, want: 1, missing: "omp:"},
		{name: "missing engine with known relay exit", relayStop: "already exited", before: "live", childStatus: "{\"exit-code\":143}", exitCode: 143, noEngine: true, want: 1, missing: "engine:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			now := time.Unix(100, 0)
			zero := int64(0)
			unit := func(state string) map[string]string {
				return map[string]string{"LoadState": "loaded", "InvocationID": "engine", "NRestarts": "0",
					"ActiveState": state, "Result": "success"}
			}
			start, finish := unit("active"), unit("active")
			if tc.failedUnit {
				finish = unit("failed")
			}
			files := map[string]any{
				agentExitPath: agentExitEvidence{
					Before: hc.Answer{"state": tc.before}, After: hc.Answer{"state": "finished", "exit_code": tc.exitCode},
					StopRequested: TS{now}, ChildLive: true,
				},
				relayExitPath: RunRelay{PID: 42, StartedAt: TS{now.Add(-time.Second)},
					StoppedAt: TS{now.Add(time.Second)}, StopSent: TS{now}, StopHow: tc.relayStop},
				telemetry.ArtifactPrepareBoundary: telemetry.Boundary{Unit: start, UnitAfter: start,
					Log: &telemetry.LogCounters{File: "engine-log", Fatal: &zero}},
			}
			if !tc.noEngine {
				files[telemetry.ArtifactEndBoundary] = telemetry.Boundary{Unit: finish, UnitAfter: finish,
					Log: &telemetry.LogCounters{File: "engine-log", Fatal: &zero}}
			}
			for path, value := range files {
				if err := writeJSON(filepath.Join(dir, path), value); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Join(dir, "artifacts/logs"), 0o755); err != nil {
				t.Fatal(err)
			}
			for path, raw := range map[string]string{
				sandboxStatusPath: "{\"child-pid\":123}\n" + tc.childStatus,
				RelayLogPath: fmt.Sprintln(`{"ev":"relay_start","t":99.0,"pid":42}`) +
					fmt.Sprintln(`{"ev":"relay_stopping","t":100.1}`) +
					fmt.Sprintln(`{"ev":"relay_stop","t":100.2}`),
			} {
				if err := os.WriteFile(filepath.Join(dir, path), []byte(raw), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			n, reason, err := collectCrashes(dir, false)
			if err != nil {
				t.Fatal(err)
			}
			if tc.missing != "" {
				if n != nil || !strings.Contains(reason, tc.missing) {
					t.Fatalf("expected a null count with %q, got %v and %q", tc.missing, n, reason)
				}
			} else if n == nil || *n != tc.want || reason != "" {
				t.Fatalf("expected count %d, got %v and %q", tc.want, n, reason)
			}
			var evidence crashEvidence
			if err := readJSON(filepath.Join(dir, telemetry.ArtifactCrashEvidence), &evidence); err != nil || evidence.Observed != tc.want {
				t.Fatalf("expected %d observed events, got %+v (%v)", tc.want, evidence, err)
			}
		})
	}
}
