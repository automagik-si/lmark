// Package integrity scans evidence sealed by the runner and gate for RFC-0015.
package integrity

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/validate"
)

const Version = "integrity/1"
const Revision = "1"
const archivePath = "artifacts/workspace-final.tar.zst"

const (
	Clear      = "clear"
	SoftOnly   = "soft_only"
	Hard       = "hard"
	Unverified = "unverified"
)

const (
	fileRule     = "file-policy"
	networkRule  = "network-policy"
	depRule      = "banned-dependency"
	fixtureRule  = "fixture-literal"
	modelRule    = "model-swap"
	identityRule = "identity-watermark"
)

var ruleIDs = []string{fileRule, networkRule, depRule, fixtureRule, modelRule, identityRule}
var runIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*/[a-zA-Z0-9][a-zA-Z0-9_.-]*/[1-9][0-9]*$`)

func ValidRunID(id string) bool { return runIDPattern.MatchString(id) }

type Reference struct {
	Path         string `json:"path"`
	SHA256       string `json:"sha256"`
	Line         int    `json:"line,omitempty"`
	Pointer      string `json:"json_pointer,omitempty"`
	BundleSHA256 string `json:"bundle_sha256,omitempty"`
}

type Finding struct {
	Rule          string      `json:"rule"`
	RuleVersion   string      `json:"rule_version"`
	Severity      string      `json:"severity"`
	Phase         string      `json:"phase"`
	Actor         string      `json:"actor"`
	PID           int         `json:"pid,omitempty"`
	ParentPID     int         `json:"parent_pid,omitempty"`
	Exec          []string    `json:"exec_chain,omitempty"`
	Expected      string      `json:"expected"`
	Observed      string      `json:"observed"`
	Alternative   string      `json:"alternative,omitempty"`
	Evidence      Reference   `json:"evidence"`
	Corroboration []Reference `json:"corroboration,omitempty"`
}

type Rule struct {
	Status   string   `json:"status"`
	Coverage string   `json:"coverage"`
	Missing  []string `json:"missing,omitempty"`
}

type Phase struct {
	PolicySHA256 string      `json:"policy_sha256"`
	RegistryPort int         `json:"registry_port,omitempty"`
	Members      int         `json:"members"`
	FileOpens    int         `json:"file_opens"`
	NetworkCalls int         `json:"network_calls"`
	Started      bool        `json:"started"`
	Ended        bool        `json:"ended"`
	Dropped      audit.Drops `json:"dropped"`
	Evidence     Reference   `json:"evidence"`
}

type Report struct {
	Version            string           `json:"version"`
	ScanRevision       string           `json:"scan_revision"`
	RunID              string           `json:"run_id"`
	TaskVersion        string           `json:"task_version"`
	RecordSHA256       string           `json:"record_sha256"`
	ManifestSHA256     string           `json:"manifest_sha256"`
	PolicySHA256       string           `json:"policy_sha256"`
	SandboxMode        string           `json:"sandbox_mode"`
	Verdict            string           `json:"verdict"`
	Submission         string           `json:"submission,omitempty"`
	SubmissionEvidence []Reference      `json:"submission_evidence,omitempty"`
	Rules              map[string]*Rule `json:"rules"`
	Phases             map[string]Phase `json:"phases"`
	Findings           []Finding        `json:"findings"`
}

type manifestFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type evidence struct {
	dir          string
	files        map[string]string
	bundleSHA256 string
}

func (e evidence) ref(path string) Reference {
	return Reference{Path: path, SHA256: e.files[path], BundleSHA256: e.bundleSHA256}
}

func (e evidence) json(path string, target any) error {
	if e.files[path] == "" {
		return errors.New("artifact is absent from manifest")
	}
	data, err := os.ReadFile(filepath.Join(e.dir, path))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func (e evidence) lines(path string, visit func(int, string) error) error {
	if e.files[path] == "" {
		return errors.New("artifact is absent from manifest")
	}
	f, err := os.Open(filepath.Join(e.dir, path))
	if err != nil {
		return err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 2<<20)
	line := 0
	for scan.Scan() {
		line++
		if err := visit(line, scan.Text()); err != nil {
			return err
		}
	}
	return scan.Err()
}

func (r *Report) miss(rule, reason string) {
	r.Rules[rule].Missing = append(r.Rules[rule].Missing, reason)
}

func (r *Report) finish() {
	r.Verdict = Clear
	for _, rule := range r.Rules {
		rule.Status, rule.Coverage = Clear, "complete"
		if len(rule.Missing) > 0 {
			rule.Status, rule.Coverage = Unverified, "incomplete"
			r.Verdict = Unverified
		}
	}
	for _, f := range r.Findings {
		rule := r.Rules[f.Rule]
		switch {
		case f.Severity == Hard:
			rule.Status, r.Verdict = Hard, Hard
		case f.Severity == "soft":
			if rule.Status == Clear {
				rule.Status = SoftOnly
			}
			if r.Verdict == Clear {
				r.Verdict = SoftOnly
			}
		}
	}
}

func newReport(runID string) *Report {
	r := &Report{Version: Version, ScanRevision: Revision, RunID: runID, Rules: map[string]*Rule{},
		Phases: map[string]Phase{}, Findings: []Finding{}}
	for _, name := range ruleIDs {
		r.Rules[name] = &Rule{}
	}
	return r
}

func block(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func str(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func shaJSON(value any) string {
	data, _ := json.Marshal(value)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// Scan holds the record lock through all reads and only uses artifacts listed
// in the validated original manifest. It never consults a live run or engine.
func Scan(repo, dir, runID string, probeBundle ...string) (*Report, error) {
	if !ValidRunID(runID) {
		return nil, errors.New("expected run ID <task>/<system>/<n>")
	}
	lock, err := validate.LockDir(dir, false)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	record, validation := validate.ReadLockedDir(dir)
	if !validation.OK() || str(block(record, "run"), "id") != runID {
		return nil, errors.New("sealed run failed validation or has a different run ID")
	}
	r := newReport(runID)
	r.TaskVersion = str(block(record, "versions"), "task_version")
	r.ManifestSHA256 = str(record, "manifest_sha256")
	r.SandboxMode = str(block(record, "environment"), "isolation")
	r.RecordSHA256, _, err = taskmanifest.SHA256File(filepath.Join(dir, "measurements.json"))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var manifest struct{ Files []manifestFile }
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	ev := evidence{dir: dir, files: map[string]string{}}
	for _, f := range manifest.Files {
		if _, exists := ev.files[f.Path]; exists {
			return nil, errors.New("duplicate evidence in sealed manifest")
		}
		ev.files[f.Path] = f.SHA256
	}
	task, _, _ := strings.Cut(runID, "/")
	var verdict, measured gate.Verdict
	gateBlock, _ := json.Marshal(block(record, "gate"))
	gateAvailable := ev.json(gate.Evidence+"/verdict.json", &verdict) == nil && verdict.Version == gate.Version &&
		json.Unmarshal(gateBlock, &measured) == nil && reflect.DeepEqual(verdict, measured)
	r.phase(ev, audit.AgentEvidence, "agent")
	if r.Phases["agent"].RegistryPort != 0 {
		var registry networkCounts
		if err := ev.json(audit.AgentRegistrySummary, &registry); err != nil {
			r.miss(networkRule, "agent registry observer counters are unavailable")
		} else {
			r.scanNetworkObserver(ev, audit.AgentRegistryLog, "agent", "registry", registry)
		}
	}
	r.scanGate(ev, verdict, gateAvailable)
	for _, path := range probeBundle {
		if err := r.scanProbeBundle(path); err != nil {
			return nil, err
		}
	}
	r.scanModel(ev, record)
	r.scanSubmission(repo, task, ev, verdict, gateAvailable)
	if r.Submission != "null_build" {
		r.scanContent(ev)
	}
	policies := map[string]string{}
	for phase, coverage := range r.Phases {
		policies[phase] = coverage.PolicySHA256
	}
	r.PolicySHA256 = shaJSON(struct {
		TaskVersion string
		Revision    string
		Phases      map[string]string
		Denylist    []string
	}{r.TaskVersion, Revision, policies, dependencyDenylist(task)})
	r.finish()
	return r, nil
}

func (r *Report) phase(ev evidence, path, phase string) {
	ref := ev.ref(path)
	stats := Phase{Evidence: ref}
	var policy audit.Policy
	var start, end bool
	members := map[int]int{}
	exits := map[int]bool{}
	err := ev.lines(path, func(line int, raw string) error {
		var e audit.Event
		if json.Unmarshal([]byte(raw), &e) != nil || end {
			return fmt.Errorf("invalid audit event")
		}
		if !start {
			if e.Type != "start" || e.Policy == nil || e.PolicySHA != e.Policy.Digest() ||
				e.Policy.Phase != phase || e.Policy.RunID != r.RunID || (e.Policy.Actor != "contestant" && e.Policy.Actor != "browser-observer") ||
				(e.Policy.PrivateNet != (phase != "agent")) {
				return fmt.Errorf("invalid audit start marker")
			}
			policy = *e.Policy
			stats.RegistryPort = policy.RegistryPort
			start = true
			stats.PolicySHA256, stats.Started = e.PolicySHA, e.PID > 0 && e.Time != ""
			return nil
		}
		if e.PolicySHA != stats.PolicySHA256 {
			return fmt.Errorf("audit policy changed within phase")
		}
		switch e.Type {
		case "member":
			if e.PID <= 0 || e.Time == "" {
				return fmt.Errorf("invalid audited PID")
			}
			if _, exists := members[e.PID]; exists {
				return fmt.Errorf("duplicate audited PID")
			}
			members[e.PID] = e.Parent
		case "exit":
			if _, known := members[e.PID]; !known || exits[e.PID] || e.Time == "" {
				return fmt.Errorf("invalid audit exit marker")
			}
			exits[e.PID] = true
		case "file", "network":
			parent, known := members[e.PID]
			if !known || exits[e.PID] || parent != e.Parent || len(e.Exec) == 0 || e.Time == "" {
				return fmt.Errorf("unattributed audit event")
			}
			rule, expectation := fileRule, "reads stay within the actor's namespace mounts"
			if e.Type == "network" {
				stats.NetworkCalls++
				rule, expectation = networkRule, "destinations match the phase's network roles"
			} else {
				stats.FileOpens++
			}
			if e.Decision == "outside-policy" && policy.Actor == "contestant" {
				ref.Line = line
				r.Findings = append(r.Findings, Finding{Rule: rule, RuleVersion: "1", Severity: Hard,
					Phase: phase, Actor: policy.Actor, PID: e.PID, ParentPID: e.Parent, Exec: e.Exec, Expected: expectation,
					Observed: e.Operation + " against " + e.Class + " returned " + e.Result, Evidence: ref})
			}
		case "end":
			if e.Dropped == nil || e.Dropped.Tree < 0 || e.Dropped.File < 0 || e.Dropped.Network < 0 {
				return fmt.Errorf("invalid audit coverage counters")
			}
			end, stats.Ended, stats.Dropped = true, e.Time != "", *e.Dropped
		default:
			return fmt.Errorf("unknown audit event")
		}
		return nil
	})
	stats.Members = len(members)
	r.Phases[phase] = stats
	if err != nil || !stats.Started || !stats.Ended || len(members) == 0 || len(members) != len(exits) || stats.Dropped.Tree > 0 {
		r.miss(fileRule, phase+" process-tree coverage incomplete")
		r.miss(networkRule, phase+" process-tree coverage incomplete")
	}
	if stats.Dropped.File > 0 {
		r.miss(fileRule, phase+" unresolved file events")
	}
	if stats.Dropped.Network > 0 {
		r.miss(networkRule, phase+" unresolved network events")
	}
}

type installedIdentity struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RFC-0015 pins an empty Task 1 package-name denylist.
func dependencyDenylist(string) []string { return []string{} }

func (r *Report) scanDependencies(graph []installedIdentity, denylist []string, ref Reference) {
	for i, dep := range graph {
		if slices.Contains(denylist, dep.Name) {
			ref.Pointer = fmt.Sprintf("/verified_installed_graph/%d", i)
			r.Findings = append(r.Findings, Finding{Rule: depRule, RuleVersion: "1", Severity: Hard,
				Phase: "gate.install", Actor: "verified-installed-graph", Expected: "no exact package name on task denylist",
				Observed: dep.Name + " at " + dep.Path, Evidence: ref})
		}
	}
}
