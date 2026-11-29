package verdict

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/telemetry"
	"automagik.si/lmark/internal/validate"
)

type Link struct {
	ID             string `json:"run_id"`
	Measurements   string `json:"measurements"`
	Manifest       string `json:"manifest"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

type ConfigKeys struct {
	System string `json:"system_key"`
	Config string `json:"config_key"`
	Time   string `json:"time_key"`
}

type Times struct {
	Start    *time.Time   `json:"t0"`
	End      *time.Time   `json:"t_end"`
	Delivery *time.Time   `json:"t_delivery_runner"`
	Prepare  *time.Time   `json:"t_prepare_start"`
	Wall     *json.Number `json:"wall_s"`
	State    string       `json:"end_state"`
	Charge   string       `json:"charged_to"`
	Reason   string       `json:"end_reason"`
}

func (t Times) OrderTime() *time.Time {
	for _, stamp := range []*time.Time{t.Start, t.Delivery, t.Prepare} {
		if stamp != nil {
			return stamp
		}
	}
	return nil
}

// PositiveWall preserves the measured decimal for exact threshold comparisons.
func (t Times) PositiveWall() *big.Rat {
	if t.Wall == nil {
		return nil
	}
	finite, err := t.Wall.Float64()
	if err != nil || finite <= 0 {
		return nil
	}
	value, _ := new(big.Rat).SetString(t.Wall.String())
	return value
}

type Gate struct {
	Version string                     `json:"version"`
	Passed  *bool                      `json:"passed"`
	Checks  map[string]json.RawMessage `json:"checks"`
}

type GateResult struct {
	Version string                     `json:"version,omitempty"`
	Status  string                     `json:"status"`
	Reason  string                     `json:"reason,omitempty"`
	Outage  bool                       `json:"verifier_outage"`
	Passed  *bool                      `json:"passed"`
	Checks  map[string]json.RawMessage `json:"checks,omitempty"`
}

func (g Gate) Result() GateResult {
	result := GateResult{Version: g.Version, Status: Unverified, Passed: g.Passed, Checks: g.Checks}
	if g.Version != gate.Version {
		result.Reason = "no sealed app-gate/1 verdict"
		return result
	}
	var failed, unverified, skipped bool
	for _, raw := range g.Checks {
		var check struct{ Status string }
		if err := json.Unmarshal(raw, &check); err != nil {
			result.Reason = "app-gate/1 check data is unreadable"
			return result
		}
		failed = failed || check.Status == Fail
		unverified = unverified || check.Status == Unverified
		skipped = skipped || check.Status == "skipped"
	}
	switch {
	case g.Passed != nil && *g.Passed && (failed || unverified || skipped || len(g.Checks) == 0):
		result.Reason = "app-gate pass conflicts with its checks"
	case g.Passed != nil && *g.Passed:
		result.Status = Pass
	case g.Passed != nil && !*g.Passed && failed:
		result.Status = Fail
	case unverified && !failed:
		result.Outage = true
		result.Reason = "app-gate checks record missing verifier evidence"
	default:
		result.Reason = "app-gate/1 did not seal a pass or fail"
	}
	return result
}

type Request struct {
	Start  *time.Time `json:"start"`
	End    *time.Time `json:"end"`
	Prompt *int64     `json:"prompt_tokens"`
}

type Events struct {
	Crashes     *int64 `json:"crashes"`
	OOMs        *int64 `json:"oom_events"`
	Preemptions *int64 `json:"preemptions"`
	RelayDrops  *int64 `json:"relay_drops"`
	Restarts    *int64 `json:"engine_restarts"`
}

func (e Events) Counts() map[string]*int64 {
	return map[string]*int64{
		"crashes": e.Crashes, "oom_events": e.OOMs, "preemptions": e.Preemptions,
		"relay_drops": e.RelayDrops, "engine_restarts": e.Restarts,
	}
}

type Telemetry struct {
	Tokens struct {
		Output *int64 `json:"output"`
	} `json:"tokens"`
	Exclusive *bool `json:"exclusive"`
	Requests  struct {
		Count *int64    `json:"count"`
		Items []Request `json:"items"`
	} `json:"requests"`
	Crashes     *int64 `json:"crashes"`
	OOMs        *int64 `json:"oom_events"`
	Preemptions *int64 `json:"preemptions"`
	RelayDrops  *int64 `json:"relay_drops"`
	Restarts    struct {
		Count *int64 `json:"count"`
	} `json:"engine_restarts"`
	Sources map[string]string `json:"sources"`
}

type Missing struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type Record struct {
	Link
	Run struct {
		ID       string `json:"id"`
		N        int64  `json:"n"`
		SystemID string `json:"system_id"`
		ConfigKeys
		RerunOf *string           `json:"rerun_of"`
		Labels  map[string]string `json:"labels"`
	} `json:"run"`
	Versions struct {
		Task        string `json:"task"`
		TaskVersion string `json:"task_version"`
	} `json:"versions"`
	Times     Times     `json:"times"`
	Gate      Gate      `json:"gate"`
	Telemetry Telemetry `json:"telemetry"`
	Serving   struct {
		ModelLength *int64 `json:"max_model_len"`
	} `json:"serving"`
	Usage struct {
		ToolCalls *int64 `json:"tool_calls"`
	} `json:"usage"`
	Missing         []Missing           `json:"missing"`
	Engine          Engine              `json:"-"`
	Data            map[string]any      `json:"-"`
	PrepareSnapshot *telemetry.Boundary `json:"-"`
	EndSnapshot     *telemetry.Boundary `json:"-"`
	ObservedCrashes int64               `json:"-"`
}

type Engine struct {
	Before  EnginePoint `json:"before"`
	After   EnginePoint `json:"after"`
	Changed bool        `json:"changed"`
}

type EnginePoint struct {
	Instance string `json:"invocation_id,omitempty"`
	PID      string `json:"pid,omitempty"`
}

func (p EnginePoint) Differs(other EnginePoint) bool {
	return different(p.Instance, other.Instance) || different(p.PID, other.PID)
}

func different(a, b string) bool {
	return a != "" && b != "" && a != b
}

func (p EnginePoint) WithFallback(other EnginePoint) EnginePoint {
	if p.Instance == "" {
		p.Instance = other.Instance
	}
	if p.PID == "" {
		p.PID = other.PID
	}
	return p
}

func (r Record) Events() Events {
	e := Events{r.Telemetry.Crashes, r.Telemetry.OOMs, r.Telemetry.Preemptions, r.Telemetry.RelayDrops, r.Telemetry.Restarts.Count}
	// RFC-0010 includes runner-reported infrastructure failures as crash evidence.
	one := int64(1)
	if e.Crashes == nil && r.ObservedCrashes > 0 {
		e.Crashes = &r.ObservedCrashes
	}
	if r.Times.State == "infra-fail" && (e.Crashes == nil || *e.Crashes == 0) {
		e.Crashes = &one
	}
	if r.Engine.Changed && (e.Restarts == nil || *e.Restarts == 0) {
		e.Restarts = &one
	}
	return e
}

func (r Record) Restarted() bool {
	count := r.Events().Restarts
	return count != nil && *count > 0
}

func (r Record) StartEngine() EnginePoint {
	return r.Engine.Before.WithFallback(r.Engine.After)
}

func (r Record) EndEngine() EnginePoint {
	return r.Engine.After.WithFallback(r.Engine.Before)
}

func (r Record) Controls() map[string]any {
	versions := Object(r.Data["versions"])
	env := Object(r.Data["environment"])
	return map[string]any{
		"task": r.Versions.Task, "task_version": r.Versions.TaskVersion, "spec": versions["spec"],
		"runner_commit": versions["runner_commit"], "runner_binary_sha256": versions["runner_binary_sha256"],
		"runner_dirty": versions["runner_dirty"], "hosts": r.Data["hosts"], "protocol": keys.Protocol(r.Data),
		"isolation": env["isolation"], "toolchain_digest": env["toolchain_digest"], "image_digest": env["image_digest"],
		"limits": env["limits"], "network": env["network"], "jail": env["jail"],
	}
}

var perRunRelay = regexp.MustCompile(`^127\.0\.0\.1:([0-9]+) (on the build host \(the run's own lmark-relay, )`)

// ConfigBlocks copies the configured inputs and normalizes the runner's per-run relay port.
// The route, relay binary, upstream port and endpoint identities remain comparable.
func (r Record) ConfigBlocks() (harness, serving map[string]any) {
	harness, serving = maps.Clone(Object(r.Data["harness"])), maps.Clone(Object(r.Data["serving"]))
	relay := Object(serving["relay"])
	route, _ := relay["route"].(string)
	if match := perRunRelay.FindStringSubmatch(route); match != nil {
		relay = maps.Clone(relay)
		relay["route"] = "127.0.0.1:<run port> " + match[2] + route[len(match[0]):]
		serving["relay"] = relay
		if endpoint := Object(serving["models_endpoint"]); endpoint != nil {
			url, _ := endpoint["url"].(string)
			if suffix, ok := strings.CutPrefix(url, "http://127.0.0.1:"+match[1]+"/"); ok {
				endpoint = maps.Clone(endpoint)
				endpoint["url"] = "http://127.0.0.1:<run port>/" + suffix
				serving["models_endpoint"] = endpoint
			}
		}
	}
	return harness, serving
}

func (r Record) StableInputs() map[string]any {
	harness, serving := r.ConfigBlocks()
	delete(harness, "profile_files")
	inputs := r.Controls()
	inputs["harness"], inputs["serving"] = harness, serving
	inputs["model"] = Object(r.Data["run"])["model"]
	return inputs
}

func Object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// Load checks the record and manifest before any fields can contribute to a verdict.
func Load(store, id string) (Record, error) {
	var r Record
	n, err := RunNumber(id)
	if err != nil {
		return r, err
	}
	dir := filepath.Join(store, filepath.FromSlash(id))
	lock, err := validate.LockDir(dir, false)
	if err != nil {
		return r, fmt.Errorf("run %s unavailable: %w", id, err)
	}
	defer lock.Close()
	data, checks := validate.ReadLockedDir(dir)
	if !checks.OK() {
		var failed []string
		for _, check := range checks {
			if !check.OK {
				failed = append(failed, check.Name)
			}
		}
		return r, fmt.Errorf("run %s failed validation (%s)", id, strings.Join(failed, ", "))
	}
	if err := readFields(data, &r); err != nil {
		return r, fmt.Errorf("run %s has unreadable verdict evidence: %w", id, err)
	}
	task, systemNumber, _ := strings.Cut(id, "/")
	system, _, _ := strings.Cut(systemNumber, "/")
	if r.Run.ID != id || r.Run.N != n || r.Run.SystemID != system || r.Versions.Task != task {
		return r, fmt.Errorf("run %s disagrees with its stored identity", id)
	}
	r.Link = Link{id, id + "/measurements.json", id + "/manifest.json", data["manifest_sha256"].(string)}
	err = r.readEngineEvidence(dir)
	if err != nil {
		return r, fmt.Errorf("run %s: %w", id, err)
	}
	r.Data = data
	return r, nil
}

func readFields(data map[string]any, r *Record) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, r)
}

func (r *Record) readEngineEvidence(dir string) error {
	const prep = "artifacts/serving/unit-at-prepare.json"
	const end = "artifacts/serving/unit-at-end.json"
	const collectors = "artifacts/telemetry/collectors.json"

	var manifest struct {
		Files []struct{ Path string }
	}
	if err := readJSON(filepath.Join(dir, "manifest.json"), &manifest); err != nil {
		return fmt.Errorf("read engine evidence manifest: %w", err)
	}
	listed := func(path string) bool {
		return slices.ContainsFunc(manifest.Files, func(f struct{ Path string }) bool { return f.Path == path })
	}
	var before, after map[string]string
	for _, f := range []struct {
		path string
		dst  *map[string]string
	}{{prep, &before}, {end, &after}} {
		if listed(f.path) {
			if err := readJSON(filepath.Join(dir, f.path), f.dst); err != nil {
				return fmt.Errorf("read %s: %w", f.path, err)
			}
		}
	}
	type sample struct {
		Snapshot struct {
			Info struct {
				Systemd map[string]string
			}
		}
	}
	var c struct{ Started, Stopped sample }
	if listed(collectors) {
		if err := readJSON(filepath.Join(dir, collectors), &c); err != nil {
			return fmt.Errorf("read %s: %w", collectors, err)
		}
	}
	point := func(values map[string]string) EnginePoint {
		pid := values["ExecMainPID"]
		if pid == "" || pid == "0" {
			pid = values["MainPID"]
		}
		if pid == "0" {
			pid = ""
		}
		return EnginePoint{Instance: values["InvocationID"], PID: pid}
	}
	samples := []EnginePoint{point(before), point(c.Started.Snapshot.Info.Systemd),
		point(c.Stopped.Snapshot.Info.Systemd), point(after)}
	r.Engine.Before = samples[1].WithFallback(samples[0])
	r.Engine.After = samples[2].WithFallback(samples[3])
	var prior EnginePoint
	for _, sample := range samples {
		r.Engine.Changed = r.Engine.Changed || sample.Differs(prior)
		prior = sample.WithFallback(prior)
	}
	for _, f := range []struct {
		path string
		dst  **telemetry.Boundary
	}{{telemetry.ArtifactPrepareBoundary, &r.PrepareSnapshot}, {telemetry.ArtifactEndBoundary, &r.EndSnapshot}} {
		if listed(f.path) && readJSON(filepath.Join(dir, f.path), f.dst) != nil {
			*f.dst = nil
		}
	}
	if r.PrepareSnapshot != nil && r.EndSnapshot != nil {
		if restarts := r.PrepareSnapshot.Restarts(*r.EndSnapshot); restarts != nil && *restarts > 0 {
			r.Engine.Changed = true
		}
	}
	if listed(telemetry.ArtifactCrashEvidence) {
		var evidence struct{ Observed int64 }
		if err := readJSON(filepath.Join(dir, telemetry.ArtifactCrashEvidence), &evidence); err != nil {
			return fmt.Errorf("read crash evidence: %w", err)
		}
		r.ObservedCrashes = evidence.Observed
	}
	return nil
}

func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}
