package blind

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/scrub"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/verdict"
)

type frozenRun struct {
	*probe.Run
	pin           sourcePin
	identity      []string
	starter       map[string]string
	publicFixture string
}

func (p Packager) open(ctx context.Context, spec RunPlan) (*frozenRun, error) {
	proof, err := p.Verify(spec.ID)(ctx, "")
	if err != nil || proof.Directory == "" || !probe.IsDigest(proof.Revision) || proof.Revision != proof.Digest {
		return nil, errors.New("offline record verification did not confirm a frozen revision")
	}
	run, err := probe.LoadRunDir(proof.Directory, spec.ID)
	if err != nil {
		return nil, errors.New("verified revision cannot be opened")
	}
	frozen, err := p.bind(run, proof, spec)
	if err != nil {
		run.Close()
	}
	return frozen, err
}

func (p Packager) bind(run *probe.Run, proof scrub.VerifiedSeal, spec RunPlan) (*frozenRun, error) {
	if run.Measurement != proof.Measurements || run.Manifest != proof.Manifest || run.Isolation != "bubblewrap" {
		return nil, errors.New("verified revision is changed or outside the private jailed rehearsal")
	}
	flags, _ := run.Eligibility.(map[string]any)
	if flags["run_official"] != false || flags["environment_official"] != false {
		return nil, errors.New("rehearsal requires an unofficial record")
	}
	var sealed struct {
		Run struct {
			Model string `json:"model"`
		} `json:"run"`
		Harness struct {
			Roles map[string]string `json:"roles"`
		} `json:"harness"`
		Served []record.Served `json:"served_by"`
		Gate   json.RawMessage `json:"gate"`
	}
	if err := run.ReadMeasurement(&sealed); err != nil {
		return nil, errors.New("verified measurements changed")
	}
	task := run.Record.Versions.Task
	doc, _, err := taskmanifest.Load(p.Repo, task)
	if err != nil {
		return nil, errors.New("pinned task manifest is unavailable")
	}
	version, err := keys.TaskVersion(doc)
	starter, _ := doc["starter_tree_sha256"].(string)
	list, listErr := taskmanifest.Listing(filepath.Join(p.Repo, "tasks", task, "starter"))
	if err != nil || version != run.Record.Versions.TaskVersion || listErr != nil || taskmanifest.TreeSHA256(list) != starter {
		return nil, errors.New("local starter does not match the sealed task version")
	}
	starterFiles := make(map[string]string, len(list))
	var public []taskmanifest.Entry
	for _, file := range list {
		starterFiles[file.Path] = "sha256:" + file.SHA256
		if local, ok := strings.CutPrefix(file.Path, "fixtures/"); ok {
			file.Path = local
			public = append(public, file)
		}
	}
	var manifest struct {
		Files []struct{ Path, SHA256 string }
	}
	raw, err := scrub.ReadPinned(run.Root, "manifest.json", run.Manifest, 8<<20)
	if err != nil || json.Unmarshal(raw, &manifest) != nil {
		return nil, errors.New("sealed artifact manifest is unavailable")
	}
	files := make(map[string]string, len(manifest.Files))
	for _, file := range manifest.Files {
		files[file.Path] = "sha256:" + file.SHA256
	}

	archive, archivePath := run.Archive, probe.Archive
	if run.Gate.Source == "sealed" {
		raw, err = scrub.ReadPinned(run.Root, gate.Evidence+"/verdict.json", files[gate.Evidence+"/verdict.json"], 8<<20)
		var artifact, measured gate.Verdict
		if err != nil || json.Unmarshal(raw, &artifact) != nil || json.Unmarshal(sealed.Gate, &measured) != nil || !same(artifact, measured) {
			return nil, errors.New("app gate does not match the verified run")
		}
	}
	if !run.ArchiveAvailable {
		if run.Gate.Source != "" || spec.Probe != "" || spec.Integrity != "" {
			return nil, errors.New("pass evidence has no corresponding sealed workspace")
		}
		raw, err = scrub.ReadPinned(run.Root, record.Chain, files[record.Chain], 64<<20)
		if err != nil {
			return nil, err
		}
		ledger, err := record.ReadChain(bytes.NewReader(raw), spec.ID)
		if err != nil || ledger.FinalSnapshot == nil {
			return nil, errors.New("verified final workspace is unavailable")
		}
		archivePath, archive = ledger.FinalSnapshot.Path, "sha256:"+ledger.FinalSnapshot.SHA256
		if files[archivePath] != archive {
			return nil, errors.New("final snapshot is outside the verified manifest")
		}
	}

	pin := sourcePin{Binding: run.Binding, Revision: proof.Revision, Seal: proof.Digest, Source: archivePath,
		Starter: "sha256:" + starter, TaskVersion: version, Families: map[string]string{}, Answers: []string{},
		Probe: spec.Probe, Integrity: spec.Integrity}
	pin.Archive = archive
	var identities []string
	addIdentity := func(value string) {
		value = strings.TrimSpace(value)
		if len(value) >= 4 && !strings.EqualFold(value, "null") {
			identities = append(identities, value)
		}
	}
	addIdentity(run.Record.Run.SystemID)
	addIdentity(sealed.Run.Model)
	for _, identity := range sealed.Harness.Roles {
		addIdentity(identity)
	}
	for _, served := range sealed.Served {
		if served.Model == "" || served.Requests <= 0 {
			continue
		}
		pin.Answers = append(pin.Answers, served.Model)
		addIdentity(served.Model)
		if family := spec.Families[served.Model]; family != "" {
			pin.Families[served.Model] = family
			addIdentity(family)
		}
	}
	pin.AnswerVerified = len(pin.Answers) > 0 && !slices.ContainsFunc(run.Record.Missing, func(m verdict.Missing) bool {
		return m.Field == "served_by" || strings.HasPrefix(m.Field, "served_by.")
	})
	for _, served := range sealed.Served {
		pin.AnswerVerified = pin.AnswerVerified && served.Source == "relay response" && served.Model != "" && served.Requests > 0
	}
	slices.Sort(pin.Answers)
	pin.Answers = slices.Compact(pin.Answers)
	return &frozenRun{run, pin, identities, starterFiles, "sha256:" + taskmanifest.TreeSHA256(public)}, nil
}

type result struct {
	Side       string        `json:"side"`
	Task       string        `json:"task"`
	Gate       string        `json:"gate_outcome"`
	GateReason string        `json:"gate_missing_reason,omitempty"`
	Integrity  string        `json:"integrity_verdict"`
	Execution  []observation `json:"execution"`
	SoftFlags  []softFlag    `json:"soft_flags"`
	Media      string        `json:"media_withheld_reason"`
}

type observation struct {
	ID                string `json:"evidence_id,omitempty"`
	Probe             string `json:"probe_id"`
	Outcome           string `json:"outcome"`
	Missing           string `json:"missing_reason,omitempty"`
	VisibleResult     *bool  `json:"result_visible,omitempty"`
	NavigationReached *bool  `json:"navigation_reached,omitempty"`
	Assertions        string `json:"assertion_coverage,omitempty"`
}

type softFlag struct {
	ID          string `json:"evidence_id"`
	Rule        string `json:"rule"`
	Observation string `json:"observation"`
	Alternative string `json:"alternative,omitempty"`
}

func (r result) forSide(side string) result {
	r.Side = side
	r.Execution = slices.Clone(r.Execution)
	for i := range r.Execution {
		if id := r.Execution[i].ID; id != "" {
			r.Execution[i].ID = side + "/" + id
		}
	}
	r.SoftFlags = slices.Clone(r.SoftFlags)
	for i := range r.SoftFlags {
		r.SoftFlags[i].ID = side + "/" + r.SoftFlags[i].ID
	}
	return r
}

func (p Packager) execution(run *frozenRun, inv *inventory) (result, error) {
	out := result{Task: run.Record.Versions.Task, Gate: run.Gate.Status, Integrity: integrity.Unverified,
		Execution: []observation{}, SoftFlags: []softFlag{}, Media: mediaReason}
	for _, check := range gate.RequiredChecks() {
		if !strings.HasPrefix(check, "public.") {
			continue
		}
		var sealed gate.Check
		if json.Unmarshal(run.Record.Gate.Checks[check], &sealed) != nil {
			continue
		}
		if sealed.Status != verdict.Pass && sealed.Status != verdict.Fail {
			continue
		}
		id := fmt.Sprintf("observation-%d", len(out.Execution)+1)
		out.Execution = append(out.Execution, observation{ID: id, Probe: "app-gate." + check, Outcome: sealed.Status})
		inv.Observations[id] = "gate-check:" + check
	}
	if run.pin.Probe != "" {
		report, err := p.Store.ReadReport(run.pin.Probe, run.Run)
		if err != nil || !probe.CompletePlan(report) {
			return out, errors.New("probe evidence differs from the verified run or pass")
		}
		out.Gate = report.Gate.Status
		for i, row := range report.Rows {
			c := report.Plan[i]
			if row.CaseName != c.Name || row.ProbeID != c.ProbeID || !equalFixture(row.Fixture, c.Fixture) {
				return out, errors.New("probe row differs from the verified pass plan")
			}
			if c.Set != "public" {
				continue
			}
			o := observation{Probe: c.ProbeID, Outcome: verdict.Unverified, Missing: "checked public observation unavailable"}
			switch row.Outcome {
			case verdict.Pass, verdict.Fail:
				if row.Observed == nil || row.Observed.Outcome != row.Outcome || out.Gate != verdict.Pass {
					return out, errors.New("probe observation differs from the verified pass")
				}
				if c.Fixture != nil && *c.Fixture != run.publicFixture || c.Fixture == nil && c.ProbeID != "viewer.tests" {
					return out, errors.New("probe observation differs from the pinned public fixtures")
				}
				o.ID, o.Outcome, o.Missing = fmt.Sprintf("observation-%d", len(out.Execution)+1), row.Outcome, ""
				inv.Observations[o.ID] = fmt.Sprintf("probe-row:%d", i+1)
				observed := row.Observed
				if observed.Transfer != nil {
					o.VisibleResult = &observed.Transfer.Leaderboard
				}
				if observed.Browser != nil {
					o.NavigationReached = &observed.Browser.NavigationReached
				}
				if observed.Test != nil {
					switch observed.Test.Assertions {
					case "verified", "missing", "unverified":
						o.Assertions = observed.Test.Assertions
					}
				}
			case "skipped":
				o.Outcome, o.Missing = "skipped", "app gate prerequisite was not met"
			}
			out.Execution = append(out.Execution, o)
		}
	}
	if len(out.Execution) == 0 {
		out.Execution = append(out.Execution, observation{Probe: "execution", Outcome: verdict.Unverified, Missing: "no verified public probe observations"})
	}
	switch out.Gate {
	case verdict.Pass, verdict.Fail:
	default:
		out.Gate, out.GateReason = verdict.Unverified, "app gate unavailable"
	}
	if run.pin.Integrity == "" {
		return out, nil
	}
	r, err := readObject[integrity.Report](p.Store, "integrity-reports", run.pin.Integrity, 16<<20)
	if err != nil || r.Version != integrity.Version || r.ScanRevision != integrity.Revision || r.RunID != run.RunID ||
		r.RecordSHA256 != run.Measurement || r.ManifestSHA256 != run.Manifest || r.ArchiveSHA256 != run.Archive ||
		r.ProbeReport != run.pin.Probe || r.TaskVersion != run.pin.TaskVersion || r.SandboxMode != run.Isolation {
		return out, errors.New("integrity evidence differs from the verified run or pass")
	}
	out.Integrity = r.Verdict
	switch r.Verdict {
	case integrity.Hard:
		return out, errors.New("confirmed hard integrity finding blocks the view")
	case integrity.Clear, integrity.SoftOnly, integrity.Unverified:
	default:
		return out, errors.New("unsupported integrity verdict")
	}
	err = out.projectFindings(r.Findings, inv)
	return out, err
}

func (r *result) projectFindings(findings []integrity.Finding, inv *inventory) error {
	for i, f := range findings {
		if f.Severity != "soft" {
			return errors.New("unsupported or hard integrity finding blocks the view")
		}
		observation, alternative := safeFinding(f.Rule)
		if observation == "" {
			return errors.New("unsupported integrity finding blocks the view")
		}
		id := fmt.Sprintf("soft-flag-%d", len(r.SoftFlags)+1)
		r.SoftFlags = append(r.SoftFlags, softFlag{id, f.Rule, observation, alternative})
		inv.Observations[id] = fmt.Sprintf("integrity-finding:%d", i+1)
	}
	return nil
}

func equalFixture(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func safeFinding(rule string) (string, string) {
	switch rule {
	case "identity-watermark":
		return "Authorship metadata warrants review", "The metadata can credit a publisher or template maintainer"
	case "file-policy":
		return "File access warrants review", ""
	case "network-policy":
		return "Network access warrants review", ""
	case "banned-dependency":
		return "A dependency warrants review", ""
	case "fixture-literal":
		return "Fixture behavior warrants review", ""
	case "model-swap":
		return "Model attribution warrants review", ""
	case "install-script":
		return "A verified manifest declares a dependency installation hook", "Install hooks can prepare assets or native code. Execution remains unconfirmed in this view."
	case "recent-package":
		return "The registry records a package name first published within the pilot window", "A legitimate package may have been published recently."
	case "unknown-package-name":
		return "The registry reported that a requested package name did not exist", "The requested name may have been mistyped."
	default:
		return "", ""
	}
}
