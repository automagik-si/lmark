package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/verdict"
)

type Row struct {
	ProbeID   string            `json:"probe_id"`
	CaseName  string            `json:"case_name"`
	Fixture   *string           `json:"fixture_digest"`
	View      *gate.Viewport    `json:"viewport"`
	Expected  any               `json:"expected"`
	Observed  *gate.Observation `json:"observed"`
	Unit      string            `json:"unit"`
	Tolerance any               `json:"tolerance"`
	Outcome   string            `json:"outcome"`
	Reason    string            `json:"reason"`
	Credit    *int              `json:"earned_credit"`
	Evidence  map[string]string `json:"evidence_digests"`
}

type Report struct {
	ArchiveAvailable bool   `json:"archive_available"`
	Version          string `json:"version"`
	Binding
	Gate               GateEvidence      `json:"app_gate"`
	Pins               Pins              `json:"pins"`
	Bundle             string            `json:"probe_bundle_digest"`
	Commit             string            `json:"scorer_commit"`
	Isolation          string            `json:"isolation"`
	Eligibility        string            `json:"eligibility"`
	Seed               string            `json:"seed"`
	Plan               []Case            `json:"plan"`
	Previous           *string           `json:"previous_report_digest"`
	ReplayOf           *string           `json:"replay_of"`
	Calibration        map[string]string `json:"calibration_receipts"`
	ControlExpectation string            `json:"control_expectation,omitempty"`
	Evidence           map[string]string `json:"evidence_digests"`
	Rows               []Row             `json:"rows"`
}

type Options struct {
	Repo, Hidden, Commit string
	Replay               string
	Port                 int
	controlFailures      []string
	controlPort          int
	DiagnosticControl    string
	controlExpectation   string
}

func (o Options) gateOptions(r *Run, out string) gate.Options {
	g := r.GateOptions(o.Repo, o.Hidden, out)
	if o.Port != 0 {
		g.Port = o.Port
		g.PortRange = [2]int{18500, 18599}
		if o.controlPort != 0 {
			g.PortRange = [2]int{o.controlPort, o.controlPort}
		}
	}
	return g
}

func reportIndex(id string) string { return filepath.Join("run-probes", id, "latest.json") }

func (s *Store) Latest(r *Run) (Report, string, error) {
	var id string
	if err := s.ReadJSON(reportIndex(r.RunID), &id); err != nil {
		return Report{}, "", err
	}
	p, err := s.ReadReport(id, r)
	return p, id, err
}

func (s *Store) ReadReport(id string, r *Run) (Report, error) {
	var p Report
	if err := s.ReadObject("probe-reports", id, &p); err != nil {
		return p, err
	}
	if p.Version != "probe-report/1" || p.Gate.Charged != r.Record.Times.Charge || p.Binding != r.Binding || p.Isolation != r.Isolation || p.Pins.TaskVersion != r.Record.Versions.TaskVersion {
		return p, errors.New("probe report disagrees with the sealed run")
	}
	var b Bundle
	if err := s.ReadObject("bundles", p.Bundle, &b); err != nil || b.Version != "probes/1" || b.Commit != p.Commit {
		return p, errors.New("probe report bundle unavailable")
	}
	if r.Gate.Status != verdict.Unverified {
		if p.Gate.Status != r.Gate.Status || p.Gate.Source != "sealed" || p.Gate.Digest == nil || r.Gate.Digest == nil || *p.Gate.Digest != *r.Gate.Digest {
			return p, errors.New("probe report gate differs from the sealed gate")
		}
	} else if p.Gate.Status != verdict.Unverified {
		if p.Gate.Source != "derived" {
			return p, errors.New("unexpected app gate source")
		}
		if p.Gate.Digest == nil {
			return p, errors.New("probe report lacks its derived app gate")
		}
		var stored derivedGate
		if err := s.ReadObject("gates", *p.Gate.Digest, &stored); err != nil || stored.Binding != r.Binding || derivedStatus(stored.Verdict) != p.Gate.Status {
			return p, errors.New("derived app gate evidence unavailable")
		}
	}
	return p, nil
}

type derivedGate struct {
	Binding
	Verdict gate.Verdict `json:"verdict"`
}

func derivedStatus(g gate.Verdict) string {
	if g.Version != gate.Version || g.Checks["archive"].Status != verdict.Pass {
		return verdict.Unverified
	}
	switch {
	case g.Passed:
		for _, key := range gate.RequiredChecks() {
			if g.Checks[key].Status != verdict.Pass {
				return verdict.Unverified
			}
		}
		return verdict.Pass
	default:
		for _, check := range g.Checks {
			if check.Status == verdict.Fail {
				return verdict.Fail
			}
		}
		return verdict.Unverified
	}
}

func (s *Store) retain(root string) (map[string]string, error) {
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return errors.New("verifier evidence has a non-regular entry")
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest, err := s.PutBytes("evidence", data)
		if err == nil {
			result[key] = digest
		}
		return err
	})
	return result, err
}

func (s *Store) Probe(ctx context.Context, r *Run, o Options) (Report, string, error) {
	return s.pass(ctx, r, o, false)
}

func (s *Store) pass(ctx context.Context, r *Run, o Options, calibration bool) (Report, string, error) {
	if r.Isolation != "bubblewrap" || r.Record.Versions.Task != "01-viewer" {
		return Report{}, "", errors.New("probes support task 01-viewer in bubblewrap")
	}
	var seed [16]byte
	rand.Read(seed[:])
	var previous, replay *string
	var prior Report
	if !calibration {
		index := filepath.Dir(reportIndex(r.RunID))
		if err := s.MkdirAll(index, 0o700); err != nil {
			return Report{}, "", err
		}
		lock, err := s.Open(index)
		if err != nil {
			return Report{}, "", err
		}
		defer lock.Close()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			return Report{}, "", err
		}
		_, digest, err := s.Latest(r)
		if err == nil {
			previous = &digest
		} else if !errors.Is(err, os.ErrNotExist) {
			return Report{}, "", err
		}
	}
	if o.Replay != "" {
		var err error
		prior, err = s.ReadReport(o.Replay, r)
		if err != nil {
			return Report{}, "", err
		}
		raw, err := hex.DecodeString(prior.Seed)
		if err != nil || len(raw) != len(seed) {
			return Report{}, "", errors.New("invalid replay seed")
		}
		copy(seed[:], raw)
		replay = &o.Replay
	}

	pins, referenceErr := s.reference(ctx, o.Repo, o.Hidden, r.Record.Versions.TaskVersion)
	var inputs *navigationInputs
	if referenceErr == nil {
		inputs, referenceErr = s.navigationInputs(o, &pins)
	}
	bundle, err := s.bundle(o.Repo, pins, o.Commit)
	if err != nil {
		return Report{}, "", err
	}
	plan := Permute(seed, Cases(pins))
	p := Report{Version: "probe-report/1", Binding: r.Binding, ArchiveAvailable: r.ArchiveAvailable, Gate: r.Gate, Pins: pins, Bundle: bundle, Commit: o.Commit, Isolation: r.Isolation,
		Eligibility: "jailed, unofficial", ControlExpectation: o.controlExpectation, Seed: hex.EncodeToString(seed[:]), Plan: plan, Previous: previous, ReplayOf: replay,
		Calibration: map[string]string{}, Evidence: map[string]string{}}
	if replay != nil {
		current, err := jcs.SHA256Key(plan)
		if err != nil {
			return p, "", err
		}
		recorded, err := jcs.SHA256Key(prior.Plan)
		if err != nil || prior.Bundle != bundle || recorded != current {
			return p, "", errors.New("replay requires the original bundle and planned cases")
		}
	}

	stage, err := os.MkdirTemp(s.Path, ".probe-")
	if err != nil {
		return p, "", err
	}
	defer os.RemoveAll(stage)
	if replay != nil {
		p.Gate = prior.Gate
	} else if p.Gate.Status == verdict.Unverified && r.ArchiveAvailable {
		out := filepath.Join(stage, "app-gate")
		v, err := gate.Verify(ctx, o.gateOptions(r, out))
		if err != nil {
			return p, "", err
		}
		digest, err := s.Put("gates", derivedGate{r.Binding, v})
		if err != nil {
			return p, "", err
		}
		p.Gate = GateEvidence{Digest: &digest, Status: derivedStatus(v), Source: "derived", Charged: r.Record.Times.Charge}
		switch p.Gate.Status {
		case verdict.Unverified:
			p.Gate.Reason = "app gate not verified"
		case verdict.Fail:
			p.Gate.Reason = "app gate recorded a measured failure"
			for name, check := range v.Checks {
				if check.Status == verdict.Fail {
					p.Gate.Failures = append(p.Gate.Failures, name)
				}
			}
			slices.Sort(p.Gate.Failures)
		}
		p.Gate.Evidence, err = s.retain(out)
		if err != nil {
			return p, "", err
		}
	}
	var requested []gate.MeasurementCase
	observed := map[string]*gate.Observation{}
	for _, d := range Definitions() {
		if calibration {
			continue
		}
		if replay != nil {
			if receipt := prior.Calibration[d.ID]; receipt != "" && s.checkReceipt(p, d.ID, receipt) {
				p.Calibration[d.ID] = receipt
			}
		} else if receipt := s.receipt(p, d.ID); receipt != "" {
			p.Calibration[d.ID] = receipt
		}
	}
	brokenGate := calibration && len(o.controlFailures) > 0 && p.Gate.Status == verdict.Fail && slices.Equal(p.Gate.Failures, o.controlFailures)
	if (p.Gate.Status == verdict.Pass || brokenGate) && r.ArchiveAvailable && p.Pins.Runtime != nil {
		for _, c := range p.Plan {
			if c.ProbeID == "viewer.transfer" && c.View != nil {
				requested = append(requested, gate.MeasurementCase{Name: c.Name, Set: c.Set, Viewport: *c.View})
			} else if c.ProbeID == "viewer.tests" {
				requested = append(requested, gate.MeasurementCase{Name: c.Name, Set: c.Set})
			} else if inputs != nil && c.View != nil && (calibration && o.controlFailures != nil || p.Calibration[c.ProbeID] != "") {
				_, key, _ := strings.Cut(c.Key, "/")
				_, key, _ = strings.Cut(key, "/")
				navigation := inputs.Keys[c.Set][key]
				data := inputs.Sets[c.Set]
				var other *fixtureData
				if c.Set == "hidden" {
					other = inputs.Sets["public"]
				}
				requested = append(requested, gate.MeasurementCase{Name: c.Name, Set: c.Set, Viewport: *c.View, Offline: c.ProbeID == "viewer.offline",
					Inspect: func(ctx context.Context, b *gate.Browser) gate.BrowserResult {
						return observeNavigation(ctx, b, c.ProbeID, navigation, data, other, inputs.Axe, c.Name)
					}})
			}
		}
		out := filepath.Join(stage, "measurement")
		observed, err = gate.Measure(ctx, o.gateOptions(r, out), requested)
		if err != nil {
			return p, "", err
		}
		p.Evidence, err = s.retain(out)
		if err != nil {
			return p, "", err
		}
	}
	p.Rows = rows(p, observed, referenceErr, calibration, brokenGate)
	digest, err := s.Put("probe-reports", p)
	if err != nil || calibration {
		return p, digest, err
	}
	return p, digest, s.Publish(reportIndex(r.RunID), digest)
}

func samePointer(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func implemented(id string) bool { return id == "viewer.transfer" || id == "viewer.tests" }

func rows(p Report, observed map[string]*gate.Observation, referenceErr error, calibration, brokenGate bool) []Row {
	definitions := map[string]Definition{}
	for _, definition := range Definitions() {
		definitions[definition.ID] = definition
	}
	result := make([]Row, 0, len(p.Plan))
	for _, c := range p.Plan {
		d := definitions[c.ProbeID]
		o := observed[c.Name]
		row := Row{ProbeID: c.ProbeID, CaseName: c.Name, Fixture: c.Fixture, View: c.View, Unit: d.Unit, Tolerance: d.Tolerance,
			Outcome: verdict.Unverified, Observed: o, Evidence: map[string]string{}}
		switch c.ProbeID {
		case "viewer.transfer":
			row.Expected = gate.TransferLimit
		case "viewer.tests":
			row.Expected = map[string]any{"exit": 0, "denied_attempts": 0, "assertion_areas": []string{"BT and intervals", "Pareto", "distributions", "score aggregation"}}
		}
		for path, digest := range p.Evidence {
			if o != nil && (path == "metadata.json" || o.EvidencePrefix != "" && strings.HasPrefix(path, o.EvidencePrefix+".")) {
				row.Evidence[path] = digest
			}
		}
		if o != nil && o.Browser != nil {
			if digest := row.Evidence[o.EvidencePrefix+".browser-evidence.json"]; digest != "" {
				row.Expected = map[string]string{"assertion_evidence_digest": digest}
			}
		}
		switch {
		case p.Gate.Status == verdict.Fail && !brokenGate:
			row.Outcome, row.Reason = "skipped", "prerequisite app gate failed"
		case !p.ArchiveAvailable:
			row.Reason = "not_rescorable: sealed workspace archive unavailable"
		case p.Gate.Status != verdict.Pass && !brokenGate:
			row.Reason = "prerequisite app gate not verified"
		case referenceErr != nil:
			row.Reason = "pinned fixture reference not verified"
		case !implemented(c.ProbeID) && !calibration && p.Calibration[c.ProbeID] == "":
			row.Reason = NavigationPending
		case o == nil:
			row.Reason = "probe measurement unavailable"
		case !calibration && p.Calibration[c.ProbeID] == "":
			row.Reason = "probe calibration not verified"
		default:
			row.Outcome, row.Reason = o.Outcome, o.Reason
			switch o.Outcome {
			case verdict.Pass:
				credit := 1
				row.Credit = &credit
			case verdict.Fail:
				credit := 0
				row.Credit = &credit
			}
		}
		result = append(result, row)
	}
	return result
}

// CompletePlan checks the required case universe and permutation against the
// report's pinned inputs. A missing row can never change the denominator.
func CompletePlan(p Report) bool {
	var seed [16]byte
	raw, err := hex.DecodeString(p.Seed)
	if err != nil || len(raw) != len(seed) || hex.EncodeToString(raw) != p.Seed {
		return false
	}
	copy(seed[:], raw)
	want := Permute(seed, Cases(p.Pins))
	if len(want) != len(p.Rows) || len(want) != len(p.Plan) {
		return false
	}
	return slices.EqualFunc(want, p.Plan, func(a, b Case) bool {
		return a.Name == b.Name && a.Key == b.Key && a.ProbeID == b.ProbeID && a.Set == b.Set && a.Action == b.Action &&
			samePointer(a.Fixture, b.Fixture) && (a.View == nil && b.View == nil || a.View != nil && b.View != nil && *a.View == *b.View)
	})
}

func (s *Store) Calibrated(p Report, id string) bool {
	return s.checkReceipt(p, id, p.Calibration[id])
}

func Summary(p Report) map[string]map[string]int {
	counts := map[string]map[string]int{}
	for _, row := range p.Rows {
		if counts[row.ProbeID] == nil {
			counts[row.ProbeID] = map[string]int{}
		}
		counts[row.ProbeID][row.Outcome]++
	}
	return counts
}

func (p Report) String() string {
	return fmt.Sprintf("%s · %s · gate %s", p.RunID, p.Eligibility, p.Gate.Status)
}
