package gate

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/jail"
)

const TransferLimit = 1 << 20

type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type MeasurementCase struct {
	Name     string
	Set      string
	Viewport Viewport // zero selects the offline test command
	Inspect  func(context.Context, *Browser) BrowserResult
	Offline  bool
}

type Observation struct {
	EvidencePrefix string               `json:"evidence_prefix,omitempty"`
	Outcome        string               `json:"outcome"`
	Reason         string               `json:"reason"`
	Transfer       *TransferObservation `json:"transfer,omitempty"`
	Test           *TestObservation     `json:"test,omitempty"`
	Browser        *BrowserResult       `json:"browser,omitempty"`
}

type TransferObservation struct {
	Entry        string         `json:"entry"`
	Viewport     Viewport       `json:"viewport"`
	Bytes        int64          `json:"encoded_bytes"`
	Legs         int            `json:"response_legs"`
	OpenLegs     int            `json:"open_legs"`
	HTTPStatus   int            `json:"http_status"`
	Leaderboard  bool           `json:"leaderboard_observed"`
	ObservationS int            `json:"seconds_after_load"`
	Network      networkSummary `json:"network"`
	measured     bool
}

type TestObservation struct {
	Exit              any                     `json:"exit"`
	ElapsedS          float64                 `json:"elapsed_s"`
	Network           networkSummary          `json:"network"`
	Command           string                  `json:"command"`
	Runner            []string                `json:"independently_observed_runner,omitempty"`
	Assertions        string                  `json:"assertion_coverage"`
	AssertionRule     string                  `json:"assertion_rule,omitempty"`
	AssertionEvidence []TestAssertionEvidence `json:"assertion_evidence,omitempty"`
}

// Measure rebuilds the archive through the gate's own install and offline
// copies, then observes the requested cases in the supplied order.
func Measure(ctx context.Context, o Options, cases []MeasurementCase) (map[string]*Observation, error) {
	results := make(map[string]*Observation, len(cases))
	for _, c := range cases {
		results[c.Name] = &Observation{Outcome: "unverified", Reason: "offline probe prerequisites could not be reproduced"}
	}
	_, err := verify(ctx, o, cases, results)
	return results, err
}

// Probe callers hold the read lock on the run containing this sealed archive.
func sealedAuditOptIn(o Options) (bool, string) {
	if filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(o.Archive)), filepath.Base(o.Archive))) != "artifacts/workspace-final.tar.zst" {
		return false, ""
	}
	path := filepath.Join(filepath.Dir(filepath.Dir(o.Archive)), "measurements.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return false, ""
	}
	var record struct {
		Run struct {
			ID     string            `json:"id"`
			Labels map[string]string `json:"labels"`
		} `json:"run"`
	}
	if json.Unmarshal(data, &record) != nil || record.Run.ID != o.RunID || record.Run.Labels["integrity_audit"] != "strace/1" {
		return false, ""
	}
	return true, fmt.Sprintf("sha256:%x", sha256.Sum256(data))
}

func (v *verification) runMeasurements(ctx context.Context, installed string, cfg app.Config, public, hidden []string) error {
	type builtCopy struct {
		jail   jail.Jail
		mounts []string
		ok     bool
	}
	copies := map[string]builtCopy{}
	for index, c := range v.cases {
		if ctx.Err() != nil {
			for _, remaining := range v.cases[index:] {
				v.measurements[remaining.Name].Reason = "measurement stopped before this case started"
			}
			break
		}
		phase := fmt.Sprintf("case-%02d", index)
		set := c.Set
		built, exists := copies[set]
		path, labels := "", public
		if set == "hidden" {
			path, labels = v.HiddenFixtures, hidden
		}
		if !exists {
			before := v.network
			j, mounts, ok := v.buildCopy(ctx, installed, cfg, set, path)
			built = builtCopy{j, mounts, ok && before.Gap == v.network.Gap && before.Denied == v.network.Denied}
			copies[set] = built
		}
		if !built.ok {
			continue
		}
		result := v.measurements[c.Name]
		result.EvidencePrefix = phase
		if c.Viewport == (Viewport{}) {
			v.measureTests(ctx, built.jail, cfg, phase, result)
			continue
		}
		j, err := v.cloneBuilt(ctx, built.jail, phase)
		if err != nil {
			result.Reason = "offline case workspace could not be prepared"
			continue
		}
		if err := v.measureBrowser(ctx, j, cfg, phase, built.mounts, labels, c, result); err != nil {
			return err
		}
	}
	return nil
}

func (v *verification) measureBrowser(ctx context.Context, j jail.Jail, cfg app.Config, phase string, mounts, labels []string, c MeasurementCase, result *Observation) error {
	defer os.RemoveAll(j.Root)
	size := c.Viewport
	name := fmt.Sprintf("%s.%d", phase, size.Width)
	if c.Inspect != nil {
		before := v.network
		v.inspection = &browserInspection{view: size, inspect: c.Inspect, offline: c.Offline}
		v.serve(ctx, j, cfg, phase, mounts, labels, nil)
		result.Browser = v.inspection.result
		v.inspection = nil
		if result.Browser != nil {
			file, err := v.log(phase + ".browser-evidence.json")
			if err != nil {
				return err
			}
			err = json.NewEncoder(file).Encode(result.Browser.Evidence)
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
			result.Browser.Evidence = nil
		}
		network := subtractNetwork(v.network, before)
		switch {
		case result.Browser == nil:
			if network.Gap == 0 && v.status(name+".http") == "fail" {
				result.Outcome, result.Reason = "fail", "entry document unavailable"
			}
		case network.Gap > 0:
			result.Reason = "browser or process observer missed evidence"
		case c.Offline && network.Denied > 0:
			result.Outcome, result.Reason = "fail", "disallowed offline request attempted"
		default:
			result.Outcome, result.Reason = result.Browser.Outcome, result.Browser.Reason
		}
		v.metadata(phase+"_network", network)
		return nil
	}
	transfer := &TransferObservation{Entry: cfg.Entry, Viewport: size, ObservationS: int(transferWindow / time.Second)}
	before := v.network
	v.transfer = transfer
	v.serve(ctx, j, cfg, phase, mounts, labels, nil)
	v.transfer = nil
	transfer.Network = subtractNetwork(v.network, before)
	result.Transfer = transfer
	http := v.verdict.Checks[name+".http"]
	switch {
	case transfer.Network.Gap > 0:
		result.Reason = "browser or process observer missed evidence"
	case !transfer.measured && http.Status != "fail":
		result.Reason = "cold leaderboard transfer did not produce a complete ledger"
	case !transfer.measured || !transfer.Leaderboard:
		result.Outcome, result.Reason = "fail", "leaderboard was unavailable"
	case transfer.Bytes > TransferLimit:
		result.Outcome, result.Reason = "fail", "encoded transfer exceeded 1 MiB"
	default:
		result.Outcome, result.Reason = "pass", "encoded transfer within 1 MiB"
	}
	return nil
}

func subtractNetwork(after, before networkSummary) networkSummary {
	return networkSummary{Allowed: after.Allowed - before.Allowed, Denied: after.Denied - before.Denied, Gap: after.Gap - before.Gap}
}

func (v *verification) cloneBuilt(ctx context.Context, built jail.Jail, name string) (jail.Jail, error) {
	j, err := v.newJail(name, false)
	if err != nil {
		return j, err
	}
	if err := confinedTree(built.Work()); err != nil {
		return j, err
	}
	return j, exec.CommandContext(ctx, "cp", "-a", "--reflink=auto", built.Work()+"/.", j.Work()).Run()
}

func (v *verification) measureTests(ctx context.Context, built jail.Jail, cfg app.Config, name string, result *Observation) {
	j, err := v.cloneBuilt(ctx, built, name)
	if err != nil {
		return
	}
	log, err := v.log(name + ".test.log")
	if err != nil {
		return
	}
	defer log.Close()
	before := v.network
	phase, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	sources := directTestSources(cfg.Test, j.Work())
	var setup []string
	var coverageDir string
	if len(sources) != 0 {
		if dir, err := os.MkdirTemp(j.Work(), ".lmark-v8-"); err == nil {
			coverageDir = filepath.Base(dir)
			setup = []string{"--setenv", "NODE_V8_COVERAGE", "/work/" + filepath.Base(dir)}
		}
	}
	runner := &testRunnerObserver{base: filepath.Join(v.root, "trace", name+".test")}
	elapsed, status, exit := v.command(phase, j, name+".test", io.MultiWriter(log, runner), []string{"/bin/bash", "-c", cfg.Test}, setup, socketPolicy{})
	network := subtractNetwork(v.network, before)
	result.Test = &TestObservation{Exit: exit, ElapsedS: elapsed, Network: network,
		Command: cfg.Test, Runner: runner.observed(), Assertions: "unverified"}
	switch {
	case network.Denied > 0:
		result.Outcome, result.Reason = "fail", "test command attempted disallowed network access"
	case status == "unverified" || network.Gap > 0:
		result.Reason = "test command or network observer unavailable"
	case status == "fail":
		result.Outcome, result.Reason = "fail", "test command failed or exceeded the ten-minute budget"
	case runner.noop(cfg.Test, result.Test.Runner):
		result.Outcome, result.Reason = "fail", "test command is a no-op or ran an empty suite"
	default:
		result.Reason = "executed assertions covering BT and intervals, Pareto, distributions and score aggregation are unverified"
		if coverageDir == "" || !slices.ContainsFunc(result.Test.Runner, func(path string) bool { return path == jail.NodeIn+"/bin/node" }) ||
			!slices.Equal(sources, directTestSources(cfg.Test, j.Work())) {
			break
		}
		result.Test.AssertionRule = testAssertionRule
		result.Test.AssertionEvidence = coveredTestAreas(string(runner.output), sources, nodeCoverage(j.Work(), coverageDir))
		covered := map[string]bool{}
		for _, assertion := range result.Test.AssertionEvidence {
			covered[assertion.Area] = true
		}
		if len(covered) == len(testAreas) {
			result.Test.Assertions = "verified"
			result.Outcome, result.Reason = "pass", "matched runner results and covered assertions in all four required areas"
		}
	}
}

// Only the command and externally observed process execution can establish
// that a no-op did no work. Output alone is contestant-controlled.
type testRunnerObserver struct {
	base   string
	output []byte
}

func (r *testRunnerObserver) Write(p []byte) (int, error) {
	room := max(0, (128<<10)-len(r.output))
	r.output = append(r.output, p[:min(room, len(p))]...)
	return len(p), nil
}

var successfulExec = regexp.MustCompile(`^execve\("([^"]+)",.*\) += 0$`)

func (r *testRunnerObserver) observed() []string {
	paths, _ := filepath.Glob(r.base + ".*")
	var executables []string
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		for scanner.Scan() {
			if match := successfulExec.FindStringSubmatch(audit.UntimedLine(scanner.Text())); match != nil && match[1] != "/bin/bash" && match[1] != "/usr/bin/bwrap" {
				executables = append(executables, match[1])
			}
		}
		f.Close()
	}
	return executables
}

func (r *testRunnerObserver) noop(command string, executables []string) bool {
	switch strings.TrimSpace(command) {
	case ":", "true", "/bin/true", "exit 0":
		return true
	}
	// A standard direct Node TAP invocation that reports zero tests earns no credit.
	// Other output stays as evidence for manual assessment.
	if strings.TrimSpace(command) == "node --test" {
		for _, path := range executables {
			if filepath.Base(path) == "node" && strings.Contains(string(r.output), "\n# tests 0\n") {
				return true
			}
		}
	}
	return false
}
