package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/stability"
	"automagik.si/lmark/internal/telemetry"
	"automagik.si/lmark/internal/tuning"
	"automagik.si/lmark/internal/validate"
	"automagik.si/lmark/internal/verdict"
)

var testStart = time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)

func runID(n int) string { return fmt.Sprintf("01-viewer/synthetic/%d", n) }

func writeJSON(t *testing.T, path string, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sealRun(t *testing.T, store string, n int, start, end time.Time, wall float64, engineBefore, engineAfter string,
	change func(map[string]any), boundaries ...*telemetry.Boundary) verdict.ConfigKeys {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "verdict", runID(1), "measurements.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]any
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	id := runID(n)
	run := verdict.Object(r["run"])
	run["id"], run["n"] = id, n
	times := verdict.Object(r["times"])
	times["t0"], times["t_end"], times["wall_s"] = start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano), wall
	if change != nil {
		change(r)
	}
	k, err := keys.Compute(r)
	if err != nil {
		t.Fatal(err)
	}
	run["system_key"], run["config_key"], run["time_key"] = k.System, k.Config, k.Time
	dir := filepath.Join(store, id)
	if err := os.MkdirAll(filepath.Join(dir, "artifacts", "serving"), 0o755); err != nil {
		t.Fatal(err)
	}
	var files []map[string]any
	for _, f := range []struct{ stage, engine string }{{"prepare", engineBefore}, {"end", engineAfter}} {
		if f.engine == "" {
			continue
		}
		name := "artifacts/serving/unit-at-" + f.stage + ".json"
		bytes := writeJSON(t, filepath.Join(dir, name), map[string]string{"InvocationID": f.engine})
		files = append(files, map[string]any{"path": name, "bytes": len(bytes), "sha256": hash(bytes)})
	}
	for i, name := range []string{telemetry.ArtifactPrepareBoundary, telemetry.ArtifactEndBoundary} {
		if i < len(boundaries) && boundaries[i] != nil {
			bytes := writeJSON(t, filepath.Join(dir, name), boundaries[i])
			files = append(files, map[string]any{"path": name, "bytes": len(bytes), "sha256": hash(bytes)})
		}
	}
	manifest := writeJSON(t, filepath.Join(dir, "manifest.json"), map[string]any{"run": id, "files": files})
	r["manifest_sha256"] = hash(manifest)
	normalized, err := jcs.Normalize(r)
	if err != nil {
		t.Fatal(err)
	}
	r = verdict.Object(normalized)
	var missing []map[string]string
	for _, path := range validate.NullPaths(r) {
		missing = append(missing, map[string]string{"field": path, "reason": "unmeasured in synthetic fixture"})
	}
	r["missing"] = missing
	writeJSON(t, filepath.Join(dir, "measurements.json"), r)
	// The verdict loader runs precisely these same six lmark validate checks.
	if checks := validate.Dir(dir); !checks.OK() {
		t.Fatalf("bad fixture %s:\n%s", id, checks)
	}
	return verdict.ConfigKeys{System: k.System, Config: k.Config, Time: k.Time}
}

func appGate(status string) map[string]any {
	checks := map[string]any{}
	for _, name := range gate.RequiredChecks() {
		checkStatus := status
		if status != "pass" && name != "manifest" {
			checkStatus = "skipped"
		}
		checks[name] = map[string]any{"status": checkStatus, "reason": "synthetic verifier fixture"}
	}
	return map[string]any{"version": gate.Version, "passed": status == "pass", "checks": checks}
}

func previewGate() map[string]any {
	checks := map[string]bool{
		"lmark_json.valid": true, "install.exit": true, "build.exit": true, "serve.started": true, "serve.entry_status": true,
	}
	return map[string]any{"version": "preview-check/1", "passed": true, "checks": checks}
}

type editRun func(map[string]any)

func tokens(output *int64) editRun {
	return func(r map[string]any) { verdict.Object(verdict.Object(r["telemetry"])["tokens"])["output"] = output }
}

func i64(value int64) *int64 { return &value }

func guardStatus(guards []verdict.Guard, name string) string {
	for _, guard := range guards {
		if guard.Name == name {
			return guard.Status
		}
	}
	return "absent"
}

func experimentPlan(n int) tuning.Plan {
	p := tuning.Plan{ID: "async", Field: "async_scheduling", Baseline: false, Candidate: true,
		Class: "output-identical", AttemptBudget: n, CachePolicy: "equal initial cache", WarmupPolicy: "same warmup",
		RestartApprovals: []tuning.RestartApproval{}, Attempts: []tuning.Attempt{}}
	for _, arm := range []string{tuning.Baseline, tuning.Candidate} {
		for range n {
			p.Order = append(p.Order, arm)
		}
	}
	return p
}

func TestExperimentVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, outcome, guard, status string
		baseline, candidate          []float64
		edits                        map[int]editRun
		budget                       int
		newEngine, approval          bool
		proof                        func(*testing.T, tuning.Result)
	}{
		{name: "RFC time tie", outcome: "reject", guard: "time_gain", status: verdict.Fail,
			baseline: []float64{96, 100, 104}, candidate: []float64{92, 96, 100},
			proof: func(t *testing.T, r tuning.Result) {
				if *r.TimeGain != 4 || *r.TimeSpread != 4 {
					t.Fatalf("gain=%v spread=%v", *r.TimeGain, *r.TimeSpread)
				}
			}},
		{name: "decimal time tie", outcome: "reject", guard: "time_gain", status: verdict.Fail,
			baseline: []float64{96.1, 100.2, 104.3}, candidate: []float64{92, 96.1, 100.2}},
		{name: "keep", outcome: "keep", guard: "time_gain", status: verdict.Pass},
		{name: "token drop", outcome: "reject", guard: "output_tokens", status: verdict.Fail,
			edits: map[int]editRun{4: tokens(i64(800)), 5: tokens(i64(800)), 6: tokens(i64(800))}},
		{name: "token MAD equality", outcome: "keep", guard: "output_tokens", status: verdict.Pass,
			edits: map[int]editRun{1: tokens(i64(900)), 3: tokens(i64(1100)), 4: tokens(i64(900)), 5: tokens(i64(900))},
			proof: func(t *testing.T, r tuning.Result) {
				if *r.TokenFloor != 900 || *r.TokenTolerance != 100 {
					t.Fatalf("floor=%v tolerance=%v", *r.TokenFloor, *r.TokenTolerance)
				}
			}},
		{name: "failed gate consumes a slot", outcome: "reject", guard: "gate_pass_rate", status: verdict.Fail,
			budget: 4, candidate: []float64{80, 84, 88, 1},
			edits: map[int]editRun{8: func(r map[string]any) { r["gate"] = appGate("fail") }},
			proof: func(t *testing.T, r tuning.Result) {
				c := r.Arms[tuning.Candidate]
				if c.A != 4 || c.P != 3 || c.G != 3 || *c.MedianWall != 84 || *c.AllAttemptFailureRate != .25 ||
					r.PassRateProducts.CandidatePassesTimesBaselineAttempts != 12 || r.PassRateProducts.BaselinePassesTimesCandidateAttempts != 16 {
					t.Fatalf("candidate counts or products incorrect: %+v %+v", c, r.PassRateProducts)
				}
			}},
		{name: "null output", outcome: "inconclusive", guard: "telemetry", status: verdict.Unverified,
			edits: map[int]editRun{4: tokens(nil)}},
		{name: "shared engine", outcome: "inconclusive", guard: "telemetry", status: verdict.Unverified,
			edits: map[int]editRun{4: func(r map[string]any) { verdict.Object(r["telemetry"])["exclusive"] = false }}},
		{name: "preview gate", outcome: "inconclusive", guard: "gate_pass_rate", status: verdict.Unverified,
			edits: map[int]editRun{4: func(r map[string]any) { r["gate"] = previewGate() }}},
		{name: "missing gate", outcome: "inconclusive", guard: "gate_pass_rate", status: verdict.Unverified,
			edits: map[int]editRun{4: func(r map[string]any) { r["gate"] = nil }}},
		{name: "unexpected restart", outcome: "inconclusive", guard: "controlled_inputs", status: verdict.Unverified, newEngine: true},
		{name: "approved restart", outcome: "keep", guard: "controlled_inputs", status: verdict.Pass, newEngine: true, approval: true},
		{name: "linked verifier outage", outcome: "keep", guard: "ledger_order", status: verdict.Pass,
			candidate: []float64{80, 80, 84, 88},
			edits: map[int]editRun{
				4: func(r map[string]any) { r["gate"] = appGate("unverified") },
				5: func(r map[string]any) { verdict.Object(r["run"])["rerun_of"] = runID(4) },
			},
			proof: func(t *testing.T, r tuning.Result) {
				c := r.Arms[tuning.Candidate]
				if c.A != 3 || c.P != 3 || c.Infra != 1 || c.VerifierOutages != 1 || c.Started != 4 ||
					*c.AllAttemptFailureRate != .25 || r.Attempts[3].State != "done" || r.Attempts[3].Slot != r.Attempts[4].Slot {
					t.Fatalf("outage attribution incorrect: %+v", c)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := t.TempDir()
			budget := tc.budget
			if budget == 0 {
				budget = 3
			}
			p := experimentPlan(budget)
			if tc.approval {
				p.SeriesIDs = map[string]string{tuning.Baseline: "original", tuning.Candidate: "restarted"}
				p.RestartApprovals = []tuning.RestartApproval{{BeforeSlot: budget + 1, Approval: "operator log 7", IdleEvidence: "queue capture 7"}}
			}
			base, cand := tc.baseline, tc.candidate
			if base == nil {
				base = []float64{96, 100, 104, 100}[:budget]
			}
			if cand == nil {
				cand = []float64{80, 84, 88, 84}[:budget]
			}
			for i, wall := range append(base, cand...) {
				n := i + 1
				isCandidate := i >= len(base)
				arm, engine := tuning.Baseline, "engine-a"
				if isCandidate {
					arm = tuning.Candidate
					if tc.newEngine {
						engine = "engine-b"
					}
				}
				start := testStart.Add(time.Duration(i) * 3 * time.Minute)
				sealRun(t, store, n, start, start.Add(time.Duration(wall*float64(time.Second))), wall, engine, engine,
					func(r map[string]any) {
						verdict.Object(r["serving"])["async_scheduling"] = isCandidate
						if edit := tc.edits[n]; edit != nil {
							edit(r)
						}
					})
				p.Attempts = append(p.Attempts, tuning.Attempt{Arm: arm, RunID: runID(n)})
			}
			r, err := tuning.Evaluate(p, store)
			if err != nil {
				t.Fatal(err)
			}
			if r.Outcome != tc.outcome || guardStatus(r.Guards, tc.guard) != tc.status {
				t.Fatalf("got %s, want %s: %+v", r.Outcome, tc.outcome, r.Guards)
			}
			if tc.proof != nil {
				tc.proof(t, r)
			}
		})
	}
}

type durationRequest struct {
	start, end int
	prompt     int64
}

func withRequests(start time.Time, entries []durationRequest) []map[string]any {
	records := make([]map[string]any, 0, len(entries))
	for _, req := range entries {
		records = append(records, map[string]any{
			"start":       start.Add(time.Duration(req.start) * time.Second).Format(time.RFC3339),
			"end":         start.Add(time.Duration(req.end) * time.Second).Format(time.RFC3339),
			"first_token": nil, "prompt_tokens": req.prompt, "output_tokens": 200,
		})
	}
	return records
}

func TestStabilityVerdict(t *testing.T) {
	healthy := []durationRequest{{0, 1800, 196608}, {1200, 3000, 235930}, {6600, 7500, 196608}, {3100, 6500, 196607}}
	zero := i64(0)
	for _, tc := range []struct {
		name, outcome, guard, status string
		edit                         editRun
		requests                     []durationRequest
		engineFromSecond             string
		gap, omitGap                 bool
		coverage                     *int64
		notIncluded                  int
	}{
		{name: "RFC CV and union at exact floors", outcome: "pass", guard: "soak", status: verdict.Pass, coverage: i64(3600)},
		{name: "observed preemption", outcome: "fail", guard: "preemptions", status: verdict.Fail, notIncluded: 3,
			edit: func(r map[string]any) { verdict.Object(r["telemetry"])["preemptions"] = 1 }},
		{name: "null counter", outcome: "inconclusive", guard: "relay_drops", status: verdict.Unverified,
			edit: func(r map[string]any) { verdict.Object(r["telemetry"])["relay_drops"] = nil }},
		{name: "legacy crash counter omitted", outcome: "inconclusive", guard: "crashes", status: verdict.Unverified,
			edit: func(r map[string]any) { delete(verdict.Object(r["telemetry"]), "crashes") }},
		{name: "short coverage", outcome: "inconclusive", guard: "soak", status: verdict.Unverified, coverage: i64(3599),
			requests: []durationRequest{{0, 3599, 235930}}},
		{name: "90 percent after window", outcome: "inconclusive", guard: "soak", status: verdict.Unverified, coverage: i64(3600),
			requests: []durationRequest{{0, 3600, 196608}, {7200, 7300, 235930}}},
		{name: "restart between runs", outcome: "fail", guard: "engine_restarts", status: verdict.Fail,
			engineFromSecond: "replacement-engine", notIncluded: 2},
		{name: "omp upgrade", outcome: "fail", guard: "controlled_inputs", status: verdict.Fail, notIncluded: 2,
			edit: func(r map[string]any) { verdict.Object(r["harness"])["version"] = "20.0.0" }},
		{name: "failed gate breaks", outcome: "fail", guard: "consecutive_block", status: verdict.Fail, notIncluded: 3,
			edit: func(r map[string]any) { r["gate"] = appGate("fail") }},
		{name: "missing gate breaks", outcome: "inconclusive", guard: "consecutive_block", status: verdict.Unverified, notIncluded: 3,
			edit: func(r map[string]any) { r["gate"] = nil }},
		{name: "rerun breaks", outcome: "fail", guard: "consecutive_block", status: verdict.Fail, notIncluded: 3,
			edit: func(r map[string]any) { verdict.Object(r["run"])["rerun_of"] = runID(1) }},
		{name: "non-done breaks", outcome: "fail", guard: "consecutive_block", status: verdict.Fail, notIncluded: 3,
			edit: func(r map[string]any) { verdict.Object(r["times"])["end_state"] = "stalled" }},
		{name: "observed gap", outcome: "pass", guard: "continuous_observation", status: verdict.Pass, gap: true},
		{name: "unobserved gap", outcome: "inconclusive", guard: "continuous_observation", status: verdict.Unverified, gap: true, omitGap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := t.TempDir()
			p := stability.Plan{ID: "repeats", N: 3, Soak: stability.SoakPlan{Workload: "synthetic tool-using viewer", RunID: runID(4)}}
			start, engine := testStart, "engine-a"
			for i, wall := range []float64{90, 100, 110} {
				end := start.Add(time.Duration(wall) * time.Second)
				var change editRun
				if i == 1 {
					change = tc.edit
					if tc.engineFromSecond != "" {
						engine = tc.engineFromSecond
					}
				}
				k := sealRun(t, store, i+1, start, end, wall, engine, engine, change)
				if i == 0 {
					p.Configuration = k
				}
				p.Runs = append(p.Runs, runID(i+1))
				start = end
				if i == 0 && tc.gap {
					start = end.Add(time.Minute)
					if !tc.omitGap {
						exclusive := true
						p.Gaps = []stability.Gap{{BeforeRun: runID(2), Start: end, End: start, Engine: engine, Exclusive: &exclusive,
							Events: verdict.Events{Crashes: zero, OOMs: zero, Preemptions: zero, RelayDrops: zero, Restarts: zero}, Evidence: "synthetic observation"}}
					}
				}
			}
			requests := tc.requests
			if requests == nil {
				requests = healthy
			}
			sealRun(t, store, 4, start, start.Add(7500*time.Second), 7500, engine, engine, func(r map[string]any) {
				verdict.Object(r["telemetry"])["requests"] = map[string]any{"count": len(requests), "items": withRequests(start, requests)}
			})
			r, err := stability.Evaluate(p, store)
			if err != nil {
				t.Fatal(err)
			}
			if r.Outcome != tc.outcome || guardStatus(r.Guards, tc.guard) != tc.status {
				t.Fatalf("got %s, want %s: %+v", r.Outcome, tc.outcome, r.Guards)
			}
			if tc.notIncluded != 0 && (r.Closed == nil || r.Block[tc.notIncluded-1].Included || r.SoakRun.Included || r.Spread != nil) {
				t.Fatalf("continued after closure: %+v", r.Closed)
			}
			if tc.coverage != nil && (r.Soak == nil || r.Soak.Coverage == nil || *r.Soak.Coverage != float64(*tc.coverage)) {
				t.Fatalf("want %d s coverage: %+v", *tc.coverage, r.Soak)
			}
			if tc.outcome == "pass" && (r.Spread.CV != .10 || r.Spread.SampleSD != 10 ||
				*r.Spread.MaxOverMin != 110.0/90 || math.Abs(r.Spread.MinOverMaxPct-9000.0/110) > 1e-12) {
				t.Fatalf("wrong RFC spread: %+v", r.Spread)
			}
		})
	}
}

func TestVerdictCommandsWriteJSON(t *testing.T) {
	t.Setenv("LMARK_RUN_STORE", filepath.Join("..", "..", "testdata", "verdict"))
	dir := t.TempDir()
	p := experimentPlan(3)
	p.Attempts = []tuning.Attempt{{Arm: tuning.Baseline, RunID: runID(1)}}
	store := os.Getenv("LMARK_RUN_STORE")
	rec, err := verdict.Load(store, runID(1))
	if err != nil {
		t.Fatal(err)
	}
	s := stability.Plan{ID: "incomplete-block", Configuration: rec.Run.ConfigKeys, N: 3,
		Runs: []string{runID(1)}, Soak: stability.SoakPlan{Workload: "declared test workload"}}
	for _, item := range []struct {
		cmd  string
		plan any
	}{{"experiment", p}, {"series", s}} {
		input := filepath.Join(dir, item.cmd+".json")
		writeJSON(t, input, item.plan)
		if err := verdictCommand(item.cmd, []string{"verdict", input}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, item.cmd+".verdict.json"))
		if err != nil {
			t.Fatal(err)
		}
		var result struct{ Outcome string }
		if err := json.Unmarshal(data, &result); err != nil || result.Outcome != "inconclusive" {
			t.Fatalf("bad %s verdict: %s, %v", item.cmd, result.Outcome, err)
		}
		writeJSON(t, input, map[string]string{"id": "malformed"})
		if err := verdictCommand(item.cmd, []string{"verdict", input}); err == nil {
			t.Fatalf("%s accepted a malformed plan", item.cmd)
		}
	}
}

func snapshot(t *testing.T, stamp time.Time, invocation, restarts string, preemptions, posts, ooms int) *telemetry.Boundary {
	t.Helper()
	unit := map[string]string{"InvocationID": invocation, "NRestarts": restarts,
		"ActiveState": "active", "Result": "success", "LoadState": "loaded"}
	data, err := json.Marshal(map[string]any{
		"unit": unit, "unit_after": unit, "started_at": stamp, "captured_at": stamp.Add(time.Millisecond),
		"metrics": map[string]any{"v": map[string]int{
			"vllm:num_preemptions_total": preemptions, "http_requests_total{handler=/v1/chat/completions,method=POST,status=2xx}": posts,
			"vllm:num_requests_running": 0, "vllm:num_requests_waiting": 0,
		}},
		"log": map[string]any{"file": "engine-log", "bytes": 123, "oom_lines": ooms, "fatal_lines": 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	var b telemetry.Boundary
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestDerivedSeriesGap(t *testing.T) {
	for _, tc := range []struct {
		name, invocation, restarts, outcome, event string
		preemptions, posts, ooms                   int
		missing, override                          bool
	}{
		{name: "all clean", invocation: "engine-a", restarts: "0", posts: 5, outcome: "pass"},
		{name: "invocation changed", invocation: "engine-b", restarts: "0", posts: 0, outcome: "fail", event: "engine_restarts"},
		{name: "automatic restart count changed", invocation: "engine-a", restarts: "1", posts: 5, outcome: "fail", event: "engine_restarts"},
		{name: "preemption", invocation: "engine-a", restarts: "0", preemptions: 1, posts: 5, outcome: "fail", event: "preemptions"},
		{name: "preemption counter reset", invocation: "engine-a", restarts: "0", preemptions: 0, posts: 5, outcome: "inconclusive"},
		{name: "OOM log", invocation: "engine-a", restarts: "0", posts: 5, ooms: 1, outcome: "fail", event: "oom_events"},
		{name: "request end count changed", invocation: "engine-a", restarts: "0", posts: 6, outcome: "inconclusive"},
		{name: "missing snapshot", invocation: "engine-a", restarts: "0", posts: 5, missing: true, outcome: "inconclusive"},
		{name: "manual override", invocation: "engine-a", restarts: "0", preemptions: 1, posts: 5, override: true, outcome: "pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := t.TempDir()
			firstEnd := testStart.Add(90 * time.Second)
			secondStart := firstEnd.Add(time.Minute)
			baseline := 0
			if tc.name == "preemption counter reset" {
				baseline = 1
			}
			first := snapshot(t, firstEnd.Add(time.Second), "engine-a", "0", baseline, 5, 0)
			second := snapshot(t, secondStart.Add(-time.Second), tc.invocation, tc.restarts, tc.preemptions, tc.posts, tc.ooms)
			if tc.missing {
				second = nil
			}
			k := sealRun(t, store, 1, testStart, firstEnd, 90, "engine-a", "engine-a", nil, nil, first)
			secondEnd := secondStart.Add(100 * time.Second)
			sealRun(t, store, 2, secondStart, secondEnd, 100, tc.invocation, tc.invocation, nil, second)
			thirdEnd := secondEnd.Add(110 * time.Second)
			sealRun(t, store, 3, secondEnd, thirdEnd, 110, tc.invocation, tc.invocation, nil)
			sealRun(t, store, 4, thirdEnd, thirdEnd.Add(7500*time.Second), 7500, tc.invocation, tc.invocation, func(r map[string]any) {
				verdict.Object(r["telemetry"])["requests"] = map[string]any{
					"count": 1, "items": withRequests(thirdEnd, []durationRequest{{0, 3600, 235930}}),
				}
			})
			p := stability.Plan{ID: "derived", Configuration: k, N: 3, Runs: []string{runID(1), runID(2), runID(3)},
				Soak: stability.SoakPlan{Workload: "synthetic", RunID: runID(4)}}
			if tc.override {
				zero, yes := int64(0), true
				p.Gaps = []stability.Gap{{BeforeRun: runID(2), Start: firstEnd, End: secondStart, Engine: "engine-a",
					Exclusive: &yes, Events: verdict.Events{Crashes: &zero, OOMs: &zero, Preemptions: &zero, RelayDrops: &zero, Restarts: &zero},
					Evidence: "manual observation"}}
			}
			result, err := stability.Evaluate(p, store)
			if err != nil {
				t.Fatal(err)
			}
			if result.Outcome != tc.outcome || len(result.Gaps) != 1 {
				t.Fatalf("outcome %s, gaps %+v, want %s: %+v", result.Outcome, result.Gaps, tc.outcome, result.Guards)
			}
			g := result.Gaps[0]
			if tc.override {
				if g.Source != "manual_override" || g.Evidence != "manual observation" {
					t.Fatalf("override was not identified: %+v", g)
				}
			} else if g.Source != "derived" {
				t.Fatalf("derived source missing: %+v", g)
			}
			switch {
			case tc.event != "":
				if n := g.Events.Counts()[tc.event]; n == nil || *n != 1 || result.Events[tc.event].Observed != 1 {
					t.Fatalf("did not record %s: gap %+v, total %+v", tc.event, g, result.Events[tc.event])
				}
			case tc.missing:
				if g.Events.Crashes != nil || g.Events.Preemptions != nil || len(g.Missing) == 0 {
					t.Fatalf("missing snapshot reported coverage: %+v", g)
				}
			case tc.posts > 5:
				if g.Exclusive == nil || *g.Exclusive || g.ForeignRequests == nil || *g.ForeignRequests != 1 || result.Closed == nil {
					t.Fatalf("foreign request did not close the series: %+v", g)
				}
			case tc.outcome == "pass":
				for name, n := range g.Events.Counts() {
					if n == nil || *n != 0 || result.Events[name].Count == nil || *result.Events[name].Count != 0 {
						t.Fatalf("did not verify zero %s", name)
					}
				}
			}
		})
	}
}
