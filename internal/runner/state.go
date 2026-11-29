package runner

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/sandbox"
)

// System is systems/<system-id>.json.
type System struct {
	ID              string         `json:"id"`
	Kind            string         `json:"kind"` // omp or null-agent
	Description     string         `json:"description"`
	Harness         string         `json:"harness,omitempty"`
	HarnessVersion  string         `json:"harness_version,omitempty"`
	Model           *string        `json:"model"`
	ModelArg        string         `json:"model_arg,omitempty"`
	Quantisation    string         `json:"quantisation,omitempty"`
	Thinking        *string        `json:"thinking"`
	ProfileTemplate *string        `json:"profile_template"`
	Serving         map[string]any `json:"serving"`
	FileSHA256      string         `json:"-"`
}

// IsNull reports whether this is the null agent.
func (s System) IsNull() bool { return s.Kind == "null-agent" }

// LoadSystem reads systems/<id>.json from the repo.
func LoadSystem(repo, id string) (System, error) {
	p := filepath.Join(repo, "systems", id+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return System{}, fmt.Errorf("no system file %s", p)
	}
	var s System
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("%s: %w", p, err)
	}
	if s.ID != id {
		return s, fmt.Errorf("%s: id %q differs from the file name", p, s.ID)
	}
	s.FileSHA256 = sha256File(p)
	return s, nil
}

// Watchdog is the stall watchdog's record (RFC-0003 section 8).
type Watchdog struct {
	StallWindowS       float64  `json:"stall_window_s"`
	Fired              bool     `json:"fired"`
	FiredAt            TS       `json:"fired_at"`
	LastProgressAt     TS       `json:"last_progress_at"`
	LastProgressSource string   `json:"last_progress_source"`
	LongestGapS        float64  `json:"longest_gap_s"`
	ProgressSources    []string `json:"progress_sources"`
}

// Terminal names the herdr terminal of the timed run.
type Terminal struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// State is artifacts/runner/state.json: everything prepare and run learned, read by record.
type State struct {
	SupplyChain           bool               `json:"supply_chain,omitempty"`
	RecordCapture         bool               `json:"record_capture,omitempty"`
	CaptureRelayRestarted bool               `json:"capture_relay_restarted,omitempty"`
	CaptureBounds         *record.Boundaries `json:"capture_bounds,omitempty"`
	RunID                 string             `json:"run_id"`
	Task                  string             `json:"task"`
	SystemID              string             `json:"system_id"`
	N                     int                `json:"n"`
	UID                   string             `json:"uid"`
	RerunOf               string             `json:"rerun_of,omitempty"`
	Labels                map[string]string  `json:"labels"`
	Phase                 string             `json:"phase"`
	AppGate               bool               `json:"app_gate,omitempty"`
	Errors                []string           `json:"errors"`
	StallWindowS          float64            `json:"stall_window_s"`
	NewSession            bool               `json:"new_session"`

	RunnerCommit       string         `json:"runner_commit"`
	RunnerDirty        bool           `json:"runner_dirty"`
	RunnerBinarySHA256 string         `json:"runner_binary_sha256"`
	JailRoot           string         `json:"jail_root"`
	Toolchain          jail.Toolchain `json:"toolchain"`

	TPrepareStart      TS              `json:"t_prepare_start"`
	TPrepareEnd        TS              `json:"t_prepare_end"`
	EnvironmentLock    map[string]any  `json:"environment_lock_live"`
	SandboxCheck       *sandbox.Result `json:"sandbox_check"`
	TWarmupStart       TS              `json:"t_warmup_start"`
	TWarmupEnd         TS              `json:"t_warmup_end"`
	WarmupOutcome      string          `json:"warmup_outcome,omitempty"`
	EngineAtWarmup     map[string]any  `json:"engine_at_warmup,omitempty"`
	EngineAfterWarmup  map[string]any  `json:"engine_after_warmup,omitempty"`
	EffectiveConfig    map[string]any  `json:"effective_config,omitempty"`
	ProfileTemplate    string          `json:"profile_template,omitempty"` // <id>@<git commit of profiles/<id>>
	ProfileSHA256      string          `json:"profile_sha256,omitempty"`
	ProfileSHA256Again string          `json:"profile_sha256_second,omitempty"`
	ProfileFiles       []any           `json:"profile_files,omitempty"`
	Roles              map[string]any  `json:"roles,omitempty"`

	Delivery         string         `json:"delivery,omitempty"`
	ArgvExact        []string       `json:"argv_exact,omitempty"` // private: carries the prompt
	Argv             []string       `json:"argv,omitempty"`       // the record's argv, prompt as a placeholder
	TDeliveryRunner  TS             `json:"t_delivery_runner"`
	Terminal         *Terminal      `json:"terminal,omitempty"`
	SendResult       map[string]any `json:"send_result,omitempty"`
	DeliveredSHA256  string         `json:"delivered_sha256,omitempty"`
	DeliveredBytes   *int64         `json:"delivered_bytes,omitempty"`
	PromptMatch      *bool          `json:"prompt_match,omitempty"`
	WrapperSeen      *bool          `json:"wrapper_seen,omitempty"`
	T0               TS             `json:"t0"`
	Observed         string         `json:"observed,omitempty"`
	EndState         string         `json:"end_state,omitempty"`
	EndReason        string         `json:"end_reason,omitempty"`
	ChargedTo        string         `json:"charged_to,omitempty"`
	TEnd             TS             `json:"t_end"`
	TEndSeen         TS             `json:"t_end_seen"`
	ExitCode         *int64         `json:"exit_code,omitempty"`
	Watchdog         *Watchdog      `json:"watchdog,omitempty"`
	BackgroundJobs   *int           `json:"background_jobs_at_end,omitempty"`
	EngineAtStart    map[string]any `json:"engine_at_delivery,omitempty"`
	EngineAtEnd      map[string]any `json:"engine_at_end,omitempty"`
	ModelsEndIssue   string         `json:"models_end_issue,omitempty"`
	TestActions      []string       `json:"test_actions,omitempty"`
	ForeignStart     []Foreign      `json:"foreign_terminals_at_delivery,omitempty"`
	ForeignEnd       []Foreign      `json:"foreign_terminals_at_end,omitempty"`
	ForeignLoad      []string       `json:"foreign_load_seen,omitempty"`
	EngineMaxRunning float64        `json:"engine_max_running_during_run"`
	Relay            *RunRelay      `json:"relay,omitempty"`
	Guards           []string       `json:"guards,omitempty"`
	GuardWaits       []string       `json:"guard_waits,omitempty"`
	GuardBusy        []string       `json:"guard_busy,omitempty"`
	RegistryConflict string         `json:"registry_conflict,omitempty"`
	RecordedAt       TS             `json:"recorded_at"`
}

func statePath(dir string) string { return filepath.Join(dir, "artifacts/runner/state.json") }

// LoadState reads a run's state.
func LoadState(dir string) (*State, error) {
	var st State
	data, err := os.ReadFile(statePath(dir))
	if err != nil {
		return nil, fmt.Errorf("no prepared run in %s", dir)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// Save writes the state atomically.
func (st *State) Save(dir string) error { return writeJSON(statePath(dir), st) }

// Jail is the run's jail.
func (st *State) Jail() jail.Jail {
	j := jail.Jail{Root: st.JailRoot, Toolchain: st.Toolchain, NewSession: st.NewSession, PrivateNetwork: st.SupplyChain}
	if st.SupplyChain {
		j.RegistryPort = gate.AgentRegistryPort
	}
	return j
}

// RunDir is the run's directory in the store.
func RunDir(runID string) string { return filepath.Join(Store(), filepath.FromSlash(runID)) }
