// Package integrity scans evidence sealed by the runner and gate for RFC-0015.
package integrity

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/probe"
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
	Rule             string      `json:"id"`
	RuleVersion      string      `json:"rule_version"`
	Severity         string      `json:"severity"`
	Phase            string      `json:"phase"`
	Actor            string      `json:"actor"`
	PID              int         `json:"pid,omitempty"`
	ParentPID        int         `json:"parent_pid,omitempty"`
	Exec             []string    `json:"exec_chain,omitempty"`
	Expected         string      `json:"expected"`
	Observed         string      `json:"observed"`
	Alternative      string      `json:"alternative,omitempty"`
	Evidence         Reference   `json:"evidence"`
	Corroboration    []Reference `json:"corroboration,omitempty"`
	EvidenceDigest   string      `json:"evidence_digest"`
	EvidenceLocation string      `json:"evidence_location"`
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
	privateAgent       bool
	Version            string           `json:"version"`
	ScanRevision       string           `json:"scan_revision"`
	RunID              string           `json:"run_id"`
	TaskVersion        string           `json:"task_version"`
	RecordSHA256       string           `json:"measurements_sha256"`
	ManifestSHA256     string           `json:"manifest_sha256"`
	PolicySHA256       string           `json:"policy_digest"`
	SandboxMode        string           `json:"isolation"`
	Verdict            string           `json:"status"`
	Submission         string           `json:"submission,omitempty"`
	SubmissionEvidence []Reference      `json:"submission_evidence,omitempty"`
	Rules              map[string]*Rule `json:"rules"`
	Phases             map[string]Phase `json:"phases"`
	Findings           []Finding        `json:"findings"`
	ArchiveSHA256      string           `json:"archive_sha256"`
	Coverage           map[string]struct {
		Status string `json:"status"`
	} `json:"coverage"`
	MissingReasons []string `json:"missing_reasons"`
	ProbeReport    string   `json:"probe_report_digest,omitempty"`
}

type manifestFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type evidence struct {
	dir          string
	files        map[string]string
	bundleSHA256 string
	store        *probe.Store
}

func (e evidence) ref(path string) Reference {
	return Reference{Path: path, SHA256: prefixed(e.files[path]), BundleSHA256: prefixed(e.bundleSHA256)}
}

func prefixed(digest string) string {
	if digest == "" || strings.HasPrefix(digest, "sha256:") {
		return digest
	}
	return "sha256:" + digest
}

func (e evidence) open(path string) (io.ReadCloser, error) {
	digest := e.files[path]
	if digest == "" {
		return nil, errors.New("artifact is absent from manifest")
	}
	if e.store == nil {
		return os.Open(filepath.Join(e.dir, path))
	}
	if !probe.IsDigest(digest) {
		return nil, errors.New("invalid probe evidence digest")
	}
	data, err := e.store.ReadFile(filepath.Join("evidence", strings.TrimPrefix(digest, "sha256:")))
	if err != nil || probe.Digest(data) != digest {
		return nil, errors.New("probe evidence unavailable or checksum mismatch")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (e evidence) json(path string, target any) error {
	f, err := e.open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(f).Decode(target)
}

func (e evidence) lines(path string, visit func(int, string) error) error {
	f, err := e.open(path)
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
	r.Coverage = map[string]struct {
		Status string `json:"status"`
	}{}
	r.MissingReasons = []string{}
	active := slices.Clone(ruleIDs)
	for _, id := range supplyRuleIDs {
		if r.Rules[id] != nil {
			active = append(active, id)
		}
	}
	for _, id := range active {
		rule := r.Rules[id]
		coverage := struct {
			Status string `json:"status"`
		}{Status: "verified"}
		rule.Status, rule.Coverage = Clear, "complete"
		if len(rule.Missing) > 0 {
			rule.Status, rule.Coverage = Unverified, "incomplete"
			if !slices.Contains(supplyRuleIDs, id) {
				r.Verdict = Unverified
			}
			coverage.Status = "unverified"
			for _, why := range rule.Missing {
				r.MissingReasons = append(r.MissingReasons, id+": "+why)
			}
		}
		r.Coverage[id] = coverage
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		f.EvidenceDigest = f.Evidence.SHA256
		f.EvidenceLocation = f.Evidence.Path
		if f.Evidence.BundleSHA256 != "" {
			f.EvidenceLocation = f.Evidence.BundleSHA256 + "/" + f.EvidenceLocation
		}
		if f.Evidence.Pointer != "" {
			f.EvidenceLocation += "#" + f.Evidence.Pointer
		}
		if f.Evidence.Line > 0 {
			f.EvidenceLocation += fmt.Sprintf(":line:%d", f.Evidence.Line)
		}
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

// Scan uses the same sealed binding as the scorer. The caller holds the
// shared lock through probe.LoadRun and all reads from the original record.
func Scan(repo string, run *probe.Run, store *probe.Store, probeRevision string, bundles ...string) (*Report, error) {
	var record map[string]any
	if err := run.ReadMeasurement(&record); err != nil {
		return nil, err
	}
	r := newReport(run.RunID)
	r.privateAgent = str(block(block(record, "run"), "labels"), "supply_chain") == "agent-loopback/1"
	r.TaskVersion = run.Record.Versions.TaskVersion
	r.ManifestSHA256 = run.Manifest
	r.ArchiveSHA256 = run.Archive
	r.SandboxMode = run.Isolation
	r.RecordSHA256 = run.Measurement
	data, err := run.Root.ReadFile("manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest struct{ Files []manifestFile }
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	ev := evidence{dir: run.Dir, files: map[string]string{}}
	for _, f := range manifest.Files {
		if _, exists := ev.files[f.Path]; exists {
			return nil, errors.New("duplicate evidence in sealed manifest")
		}
		ev.files[f.Path] = f.SHA256
	}
	task := run.Record.Versions.Task
	var verdict, measured gate.Verdict
	gateBlock, _ := json.Marshal(block(record, "gate"))
	gateAvailable := ev.json(gate.Evidence+"/verdict.json", &verdict) == nil && verdict.Version == gate.Version &&
		json.Unmarshal(gateBlock, &measured) == nil && reflect.DeepEqual(verdict, measured)
	r.phase(ev, audit.AgentEvidence, "agent")
	if r.privateAgent {
		var receipt struct {
			Valid bool `json:"valid"`
		}
		if ev.json(gate.AgentRegistryEvidence+"/"+gate.NetworkReceipt, &receipt) != nil || !receipt.Valid {
			r.miss(networkRule, "private agent readback unavailable")
		}
		r.scanSupplyPhase(ev, gate.AgentRegistryEvidence, "agent")
	}
	if r.Phases["agent"].RegistryPort != 0 {
		var registry networkCounts
		if err := ev.json(audit.AgentRegistrySummary, &registry); err != nil {
			r.miss(networkRule, "agent registry observer counters are unavailable")
		} else {
			r.scanNetworkObserver(ev, audit.AgentRegistryLog, "agent", "registry", registry)
		}
	}
	r.scanGate(ev, verdict, gateAvailable)
	for _, path := range bundles {
		if err := r.scanProbeBundle(path); err != nil {
			return nil, err
		}
	}
	if err := r.scanW9Probe(store, run, probeRevision); err != nil {
		return nil, err
	}
	r.scanModel(ev, record)
	r.scanSubmission(repo, task, ev, verdict, gateAvailable)
	if r.Submission != "null_build" {
		if gateAvailable && verdict.Checks["fixtures"].Status == "pass" {
			r.scanContent(ev)
		} else {
			r.contentGaps()
		}
	}
	policies := map[string]string{}
	for phase, coverage := range r.Phases {
		policies[phase] = coverage.PolicySHA256
	}
	r.PolicySHA256 = prefixed(shaJSON(struct {
		TaskVersion string
		Revision    string
		Phases      map[string]string
		Denylist    []string
	}{r.TaskVersion, Revision, policies, dependencyDenylist(task)}))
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
				(e.Policy.PrivateNet != (phase != "agent" || r.privateAgent)) {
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
