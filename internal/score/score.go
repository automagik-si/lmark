package score

import (
	"errors"
	"math/big"
	"os"
	"syscall"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/verdict"
)

const Spec = "lmark/0.3"
const Output = "scores/lmark/0.3.json"
const floor, capScore = 50, 2000

type CaseTotal struct {
	Planned    int     `json:"planned"`
	Pass       int     `json:"pass"`
	Fail       int     `json:"fail"`
	Unverified int     `json:"unverified"`
	Skipped    int     `json:"skipped"`
	Fraction   *string `json:"raw_fraction"`
}

type Result struct {
	Score   *int              `json:"score"`
	Layer   *string           `json:"unrounded_probe_layer"`
	Status  string            `json:"status"`
	Reasons []verdict.Missing `json:"missing_reasons"`
	Zero    []string          `json:"zero_reasons"`
}

type Snapshot struct {
	probe.Binding
	Spec          string               `json:"spec"`
	Task          string               `json:"task"`
	TaskVersion   string               `json:"task_version"`
	SystemID      string               `json:"system_id"`
	SystemKey     string               `json:"system_key"`
	Isolation     string               `json:"isolation"`
	Eligibility   any                  `json:"original_eligibility"`
	Label         string               `json:"label"`
	RerunOf       *string              `json:"rerun_of"`
	ChargedTo     string               `json:"charged_to"`
	Scorer        string               `json:"scorer_version"`
	Annotations   *string              `json:"annotations_sha256"`
	Gate          probe.GateEvidence   `json:"app_gate"`
	Integrity     Integrity            `json:"integrity"`
	ProbeBundle   *string              `json:"probe_bundle_digest"`
	ProbeReport   *string              `json:"probe_report_digest"`
	ProbePins     *probe.Pins          `json:"probe_pins"`
	Totals        map[string]CaseTotal `json:"probe_case_totals"`
	RawMean       *string              `json:"raw_probe_mean"`
	Anchor        *string              `json:"anchor_version"`
	AnchorDigest  *string              `json:"anchor_manifest_digest"`
	ReferenceMean *string              `json:"reference_mean"`
	Floor         int                  `json:"floor"`
	Cap           int                  `json:"cap"`
	Judge         *string              `json:"judge_snapshot"`
	Arena         *string              `json:"arena_snapshot"`
	Result
	ID string `json:"snapshot_id,omitempty"`
}

type inputs struct {
	gate      probe.GateEvidence
	integrity Integrity
	mean      *big.Rat
	report    *probe.Report
	reportID  string
	totals    map[string]CaseTotal
}

func ratio(measure, reference *big.Rat, lowerIsBetter bool) *big.Rat {
	if measure == nil || reference == nil || reference.Sign() <= 0 || measure.Sign() < 0 {
		return nil
	}
	if lowerIsBetter {
		if measure.Sign() == 0 {
			return nil
		}
		return new(big.Rat).Quo(reference, measure)
	}
	return new(big.Rat).Quo(measure, reference)
}

func bounded(r *big.Rat) *big.Rat {
	value := new(big.Rat).Mul(r, big.NewRat(1000, 1))
	for _, limit := range []struct {
		value int64
		sign  int
	}{{floor, -1}, {capScore, 1}} {
		bound := big.NewRat(limit.value, 1)
		if value.Cmp(bound) == limit.sign {
			return bound
		}
	}
	return value
}

func roundHalfUp(n *big.Rat) int {
	adjusted := new(big.Rat).Add(n, big.NewRat(1, 2))
	return int(new(big.Int).Quo(adjusted.Num(), adjusted.Denom()).Int64())
}

func fraction(value *big.Rat) *string {
	if value == nil {
		return nil
	}
	s := value.RatString()
	return &s
}

func evaluate(in inputs, reference *big.Rat, archive bool) Result {
	result := Result{Status: "unverified", Reasons: []verdict.Missing{
		{Field: "judge_snapshot", Reason: "layer not active"}, {Field: "arena_snapshot", Reason: "layer not active"},
	}, Zero: []string{}}
	missing := func(field, reason string) {
		result.Reasons = append(result.Reasons, verdict.Missing{Field: field, Reason: reason})
	}
	if in.gate.Status == verdict.Fail && in.gate.Charged == "system" {
		if len(in.gate.Failures) == 0 {
			result.Zero = append(result.Zero, "measured app gate failure")
		}
		for _, id := range in.gate.Failures {
			result.Zero = append(result.Zero, "measured app gate failure: "+id)
		}
	} else if in.gate.Status != verdict.Pass {
		missing("app_gate", "app gate not verified as a system-charged outcome")
	}
	for _, id := range in.integrity.Hard {
		result.Zero = append(result.Zero, "hard integrity flag: "+id)
	}
	if in.integrity.Status != "clear" && in.integrity.Status != "soft_only" && len(in.integrity.Hard) == 0 {
		missing("integrity", "integrity not verified")
	}
	if in.mean == nil {
		reason := "required probe evidence not verified"
		if !archive {
			reason = "not_rescorable: sealed workspace archive unavailable"
		} else if in.gate.Status == verdict.Fail {
			reason = "prerequisite app gate failed"
		}
		missing("probe_layer", reason)
	}
	if reference == nil || reference.Sign() <= 0 {
		missing("anchor", "positive verified anchor/0 reference unavailable")
	}
	if len(result.Zero) > 0 {
		zero := 0
		result.Status, result.Score = "zero", &zero
		return result
	}
	if !archive {
		result.Status = "not_rescorable"
	}
	if archive && len(result.Reasons) == 2 {
		r := ratio(in.mean, reference, false)
		if r != nil {
			unrounded := bounded(r)
			display := roundHalfUp(unrounded)
			result.Status, result.Score, result.Layer = "scored", &display, fraction(unrounded)
		}
	}
	return result
}

func probeTotals(p *probe.Report, calibrated func(string) bool) (map[string]CaseTotal, *big.Rat) {
	totals := map[string]CaseTotal{}
	definitions := probe.Definitions()
	for _, c := range probe.Cases(probe.Pins{}) {
		total := totals[c.ProbeID]
		total.Planned++
		total.Unverified++
		totals[c.ProbeID] = total
	}
	if p == nil || !probe.CompletePlan(*p) {
		return totals, nil
	}
	calibration := map[string]bool{}
	for _, d := range definitions {
		calibration[d.ID] = calibrated(d.ID)
	}
	for i, r := range p.Rows {
		c := p.Plan[i]
		t := totals[c.ProbeID]
		if r.ProbeID != c.ProbeID || r.CaseName != c.Name {
			continue
		}
		switch {
		case r.Outcome == "skipped":
			t.Skipped++
			t.Unverified--
		case r.Outcome == verdict.Pass && r.Credit != nil && *r.Credit == 1 && calibration[c.ProbeID]:
			t.Pass++
			t.Unverified--
		case r.Outcome == verdict.Fail && r.Credit != nil && *r.Credit == 0 && calibration[c.ProbeID]:
			t.Fail++
			t.Unverified--
		}
		totals[c.ProbeID] = t
	}
	sum := new(big.Rat)
	complete := true
	for _, d := range definitions {
		t := totals[d.ID]
		if t.Unverified != 0 || t.Skipped != 0 || t.Pass+t.Fail != t.Planned {
			complete = false
			continue
		}
		f := big.NewRat(int64(t.Pass), int64(t.Planned))
		t.Fraction = fraction(f)
		sum.Add(sum, f)
		totals[d.ID] = t
	}
	if !complete {
		return totals, nil
	}
	return totals, sum.Quo(sum, big.NewRat(int64(len(definitions)), 1))
}

func readInputs(s *probe.Store, r *probe.Run, reportID string) (inputs, error) {
	in := inputs{gate: r.Gate}
	var report probe.Report
	var err error
	if reportID == "" {
		report, reportID, err = s.Latest(r)
	} else {
		report, err = s.ReadReport(reportID, r)
	}
	if err == nil {
		in.report, in.reportID, in.gate = &report, reportID, report.Gate
	}
	in.integrity, err = loadIntegrity(s, r)
	if err != nil {
		return in, err
	}
	in.totals, in.mean = probeTotals(in.report, func(id string) bool { return s.Calibrated(*in.report, id) })
	return in, nil
}

func Create(s *probe.Store, r *probe.Run, runs, commit, system, reportID string) (Snapshot, error) {
	if r.Isolation != "bubblewrap" || r.Record.Versions.Task != "01-viewer" {
		return Snapshot{}, errors.New("score supports task 01-viewer in bubblewrap")
	}
	if system != "" {
		if err := registerAnchor(s, r, system); err != nil {
			return Snapshot{}, err
		}
	}
	in, err := readInputs(s, r, reportID)
	if err != nil {
		return Snapshot{}, err
	}
	p := Snapshot{Binding: r.Binding, Spec: Spec, Task: r.Record.Versions.Task, TaskVersion: r.Record.Versions.TaskVersion,
		SystemID: r.Record.Run.SystemID, SystemKey: r.Record.Run.System, Isolation: r.Isolation, Eligibility: r.Eligibility,
		Label: "jailed, unofficial", RerunOf: r.Record.Run.RerunOf, ChargedTo: r.Record.Times.Charge,
		Scorer: Spec + "+" + commit, Annotations: r.Annotations, Gate: in.gate, Integrity: in.integrity,
		Totals: in.totals, RawMean: fraction(in.mean), Floor: floor, Cap: capScore}
	var reference *big.Rat
	var anchorUnavailable bool
	if in.report != nil {
		p.ProbeBundle, p.ProbeReport, p.ProbePins = &in.report.Bundle, &in.reportID, &in.report.Pins
		anchor, digest, err := resolveAnchor(s, r, runs, in.report)
		anchorUnavailable = err != nil
		if err == nil && digest != "" {
			p.Anchor, p.AnchorDigest = &anchor.Version, &digest
			reference, _ = new(big.Rat).SetString(anchor.Mean)
			p.ReferenceMean = fraction(reference)
		}
	}
	p.Result = evaluate(in, reference, r.ArchiveAvailable)
	if anchorUnavailable {
		for i, reason := range p.Reasons {
			if reason.Field == "anchor" {
				p.Reasons[i].Reason = "anchor/0 evidence could not be verified"
			}
		}
	}
	err = publish(s, r, &p)
	return p, err
}

func snapshotID(p Snapshot) (string, error) {
	p.ID = ""
	return jcs.SHA256Key(p)
}

func publish(s *probe.Store, r *probe.Run, p *Snapshot) error {
	id, err := snapshotID(*p)
	if err != nil {
		return err
	}
	p.ID = id
	raw, err := jcs.Canonicalize(*p)
	if err != nil {
		return err
	}
	// The filename is the digest of the payload without its snapshot ID.
	if err := probe.Write(s.Root, "snapshots/"+id[len("sha256:"):]+".json", raw, true); err != nil {
		return err
	}
	// Earlier sealed run directories are read-only. Serialize the addition of
	// the derived directory with record writers and recheck the input pair
	// after upgrading the shared record lock.
	if err := syscall.Flock(int(r.Lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	for path, digest := range map[string]string{"measurements.json": r.Measurement, "manifest.json": r.Manifest} {
		got, err := r.Root.ReadFile(path)
		if err != nil {
			return err
		}
		if probe.Digest(got) != digest {
			return errors.New("sealed record changed during scoring")
		}
	}
	annotation, err := r.Root.ReadFile("annotations.jsonl")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if (r.Annotations == nil) != errors.Is(err, os.ErrNotExist) || r.Annotations != nil && probe.Digest(annotation) != *r.Annotations {
		return errors.New("annotations changed during scoring")
	}
	if _, err := r.Root.Stat("scores"); errors.Is(err, os.ErrNotExist) {
		info, err := r.Lock.Stat()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if err := r.Lock.Chmod(mode | 0o200); err != nil {
			return err
		}
		mkdir := r.Root.Mkdir("scores", 0o700)
		restore := r.Lock.Chmod(mode)
		if err := errors.Join(mkdir, restore); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return probe.Write(r.Root, Output, raw, false)
}

// VerifySnapshot resolves an archived score/0.3 snapshot for a sealed run
// without publishing it or changing the original score.
func VerifySnapshot(s *probe.Store, id string, binding probe.Binding) error {
	if !probe.IsDigest(id) {
		return errors.New("invalid score snapshot ID")
	}
	var snapshot Snapshot
	if err := s.ReadJSON("snapshots/"+id[len("sha256:"):]+".json", &snapshot); err != nil {
		return err
	}
	got, err := snapshotID(snapshot)
	if err != nil || got != id || snapshot.ID != id || snapshot.Spec != Spec || snapshot.Binding != binding {
		return errors.New("score snapshot does not match its digest or sealed run")
	}
	return nil
}

// BoundedHigher applies the existing lmark range to a nonnegative measure
// relative to a positive reference, retaining full rational precision.
func BoundedHigher(measure, reference *big.Rat) *string {
	if r := ratio(measure, reference, false); r != nil {
		return fraction(bounded(r))
	}
	return nil
}
