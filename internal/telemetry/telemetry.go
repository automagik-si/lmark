// Package telemetry implements lmark's process and serving telemetry (RFC-0006): collectors that run outside the
// agent's jail around a run, and the summariser that turns their raw files into the record's `telemetry` block.
// See README.md for the interface, the fields, the sources and the artifacts.
package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Telemetry is the interface the runner (W1, package runner) calls. Declared here with the same method set, so
// both branches compile alone; the assertions below keep the two in step.
type Telemetry interface {
	Baseline(runDir string) error
	Start(runDir, runID string) (TelemetryRun, error)
	InfraEvidence(runDir string, tEnd time.Time, window time.Duration) ([]string, error)
	Summarize(runDir string, t0, tEnd time.Time, sessionPaths []string) (block json.RawMessage, missing json.RawMessage, err error)
}

// TelemetryRun is the handle of the collectors of one run.
type TelemetryRun interface {
	Progress() map[string]*int64
	Stop() error
}

var (
	_ Telemetry    = (*Collector)(nil)
	_ TelemetryRun = (*Run)(nil)
)

// Config says where the collectors run and what they read. DefaultConfig fills it from the environment.
type Config struct {
	Remote       string // "incus": commands run in the container through incus exec; "local": on this host (tests)
	IncusTarget  string
	IncusProject string
	EngineHost   string
	EnginePort   int
	EngineLog    string // engine log path inside the container
	EngineUnit   string // systemd unit of the engine inside the container
	RemotePython string
	NvidiaSMI    string

	ScrapeEvery      time.Duration
	ScrapeFullEvery  int // a full sample every N scrapes; the others carry only changed series
	GPUEveryMS       int
	BaselineDuration time.Duration

	RelayLog   string // JSONL log written by cmd/lmark-relay on the build host
	RelayStats string // its 128-byte stats file

	HostKernelLog string // journalctl binary for the build host's kernel log; "off" disables it
	StopTimeout   time.Duration
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return def
}

func envDur(name string, def time.Duration) time.Duration {
	if v, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil {
		return time.Duration(v * float64(time.Second))
	}
	return def
}

// RelayStateDir is where cmd/lmark-relay keeps its log and stats by default: $XDG_STATE_HOME/inkling-relay.
func RelayStateDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "inkling-relay")
}

// DefaultConfig is the first-light topology (README.md, Configuration), overridable by LMARK_* variables.
func DefaultConfig() Config {
	return Config{
		Remote:           env("LMARK_TELEMETRY_REMOTE", "incus"),
		IncusTarget:      env("LMARK_INCUS_TARGET", "gpu-host-os:gpu-workbench"),
		IncusProject:     env("LMARK_INCUS_PROJECT", "arcak-svc"),
		EngineHost:       env("LMARK_ENGINE_HOST", "127.0.0.1"),
		EnginePort:       envInt("LMARK_ENGINE_PORT", 8000),
		EngineLog:        env("LMARK_ENGINE_LOG", "/models/logs/serve-agent.log"),
		EngineUnit:       env("LMARK_ENGINE_UNIT", "serve-agent"),
		RemotePython:     env("LMARK_REMOTE_PYTHON", "python3"),
		NvidiaSMI:        env("LMARK_NVIDIA_SMI", "nvidia-smi"),
		ScrapeEvery:      envDur("LMARK_SCRAPE_EVERY_S", time.Second),
		ScrapeFullEvery:  envInt("LMARK_SCRAPE_FULL_EVERY", 60),
		GPUEveryMS:       envInt("LMARK_GPU_EVERY_MS", 1000),
		BaselineDuration: envDur("LMARK_BASELINE_S", 60*time.Second),
		RelayLog:         env("LMARK_RELAY_LOG", filepath.Join(RelayStateDir(), "relay.jsonl")),
		RelayStats:       env("LMARK_RELAY_STATS", filepath.Join(RelayStateDir(), "relay.stats")),
		HostKernelLog:    env("LMARK_HOST_KERNEL_LOG", "journalctl"),
		StopTimeout:      envDur("LMARK_STOP_TIMEOUT_S", 8*time.Second),
	}
}

func (c Config) describe() map[string]any {
	return map[string]any{"remote": c.Remote, "incus_target": c.IncusTarget, "incus_project": c.IncusProject,
		"engine": c.EngineHost + ":" + strconv.Itoa(c.EnginePort), "engine_log": c.EngineLog,
		"engine_unit": c.EngineUnit, "scrape_every_s": c.ScrapeEvery.Seconds(), "scrape_full_every": c.ScrapeFullEvery,
		"gpu_every_ms": c.GPUEveryMS, "baseline_s": c.BaselineDuration.Seconds(), "relay_log": c.RelayLog,
		"relay_stats": c.RelayStats, "host_kernel_log": c.HostKernelLog}
}

// Collector implements Telemetry.
type Collector struct {
	cfg Config
}

// New returns a Collector for cfg (usually DefaultConfig()).
func New(cfg Config) *Collector { return &Collector{cfg: cfg} }

// Artifact paths, relative to the run directory.
const (
	ArtifactMetrics        = "artifacts/telemetry/vllm-metrics.jsonl"
	ArtifactNvidia         = "artifacts/telemetry/nvidia-smi.csv"
	ArtifactRelayLog       = "artifacts/logs/relay.log"
	ArtifactEngineLog      = "artifacts/logs/engine.log"
	ArtifactSessionSummary = "artifacts/telemetry/session-summary.json"
	ArtifactBaseline       = "artifacts/telemetry/baseline.json"
	ArtifactBaselineCSV    = "artifacts/telemetry/baseline-nvidia-smi.csv"
	ArtifactEngineStream   = "artifacts/telemetry/engine-log-stream.txt"
	ArtifactCollectors     = "artifacts/telemetry/collectors.json"
	ArtifactCollectorsLog  = "artifacts/telemetry/collectors.log"
	ArtifactDetail         = "artifacts/telemetry/telemetry-detail.json"
)

func ensureDirs(runDir string) error {
	for _, d := range []string{"artifacts/telemetry", "artifacts/logs"} {
		if err := os.MkdirAll(filepath.Join(runDir, d), 0o755); err != nil {
			return err
		}
	}
	return nil
}
