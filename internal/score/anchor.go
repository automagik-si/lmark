package score

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/verdict"
)

type Anchor struct {
	Version string `json:"version"`
	probe.Binding
	Task        string      `json:"task"`
	TaskVersion string      `json:"task_version"`
	SystemKey   string      `json:"system_key"`
	Isolation   string      `json:"isolation"`
	Label       string      `json:"label"`
	Spec        string      `json:"spec"`
	ProbeBundle string      `json:"probe_bundle_digest"`
	ProbeReport string      `json:"anchor_probe_report_digest"`
	Integrity   string      `json:"integrity_digest"`
	Gate        string      `json:"gate_digest"`
	Mean        string      `json:"reference_mean"`
	Earlier     []Exclusion `json:"earlier_runs"`
}

type Exclusion struct {
	ID     string `json:"run_id"`
	Reason string `json:"reason"`
}

func anchorPath(r *probe.Run) (string, error) {
	task := r.Record.Versions.TaskVersion
	if !probe.IsDigest(task) {
		return "", errors.New("invalid anchor task version")
	}
	return filepath.Join("anchor", "0", r.Record.Versions.Task, strings.TrimPrefix(task, "sha256:")), nil
}

func registerAnchor(s *probe.Store, r *probe.Run, key string) error {
	if !probe.IsDigest(key) {
		return errors.New("anchor system must be a sealed Inkling-2-Mini system key")
	}
	dir, err := anchorPath(r)
	if err != nil {
		return err
	}
	raw, err := jcs.Canonicalize(key)
	if err != nil {
		return err
	}
	return probe.Write(s.Root, filepath.Join(dir, "system.json"), raw, true)
}

func resolveAnchor(s *probe.Store, candidate *probe.Run, runs string, p *probe.Report) (Anchor, string, error) {
	var empty Anchor
	dir, err := anchorPath(candidate)
	if err != nil {
		return empty, "", err
	}
	var key string
	if err := s.ReadJSON(filepath.Join(dir, "system.json"), &key); errors.Is(err, os.ErrNotExist) {
		return empty, "", nil
	} else if err != nil || !probe.IsDigest(key) {
		return empty, "", errors.New("invalid anchor system registration")
	}
	handle, err := s.Open(dir)
	if err != nil {
		return empty, "", err
	}
	defer handle.Close()
	if err := syscall.Flock(int(handle.Fd()), syscall.LOCK_EX); err != nil {
		return empty, "", err
	}
	bundle := strings.TrimPrefix(p.Bundle, "sha256:")
	index := filepath.Join(dir, "passes", bundle+".json")
	var digest string
	if err := s.ReadJSON(index, &digest); err == nil {
		var a Anchor
		err := s.ReadObject("anchor-manifests", digest, &a)
		if err == nil && (a.Version != "anchor/0" || a.SystemKey != key || a.TaskVersion != candidate.Record.Versions.TaskVersion || a.ProbeBundle != p.Bundle || a.Isolation != p.Isolation) {
			err = errors.New("anchor manifest differs from cohort")
		}
		return a, digest, err
	} else if !errors.Is(err, os.ErrNotExist) {
		return empty, "", err
	}

	freeze := filepath.Join(dir, "frozen.json")
	var frozen Anchor
	var ids []string
	if err := s.ReadJSON(freeze, &frozen); err == nil {
		ids = []string{frozen.RunID}
	} else if !errors.Is(err, os.ErrNotExist) {
		return empty, "", err
	} else if ids, err = anchorCandidates(runs, candidate.Record.Versions.Task); err != nil {
		return empty, "", err
	}
	earlier := append([]Exclusion{}, frozen.Earlier...)
	for _, id := range ids {
		r, err := probe.LoadRun(runs, id)
		if err != nil {
			return empty, "", fmt.Errorf("cannot verify anchor candidate %s: %w", id, err)
		}
		if r.Record.Run.System != key || r.Record.Versions.TaskVersion != candidate.Record.Versions.TaskVersion || r.Isolation != p.Isolation {
			r.Close()
			continue
		}
		var identity struct {
			Run struct {
				Model string `json:"model"`
			}
			Harness struct {
				Roles map[string]string
			}
		}
		recordErr := r.ReadMeasurement(&identity)
		in, err := readInputs(s, r, "")
		r.Close()
		if recordErr != nil || err != nil {
			return empty, "", errors.Join(recordErr, err)
		}
		model := identity.Harness.Roles["default"]
		if model == "" {
			model = identity.Run.Model
		}
		reason := anchorExclusion(model, in, p)
		if !r.ArchiveAvailable {
			reason = "sealed anchor workspace archive unavailable"
		}
		if frozen.RunID != "" && r.Binding != frozen.Binding {
			reason = "frozen anchor record changed"
		}
		if reason != "" {
			earlier = append(earlier, Exclusion{id, reason})
			continue
		}
		a := Anchor{Version: "anchor/0", Binding: r.Binding, Task: r.Record.Versions.Task, TaskVersion: r.Record.Versions.TaskVersion,
			SystemKey: key, Isolation: r.Isolation, Label: "jailed, unofficial", Spec: Spec, ProbeBundle: p.Bundle,
			ProbeReport: in.reportID, Integrity: *in.integrity.Digest, Gate: *in.gate.Digest, Mean: in.mean.RatString(), Earlier: earlier}
		digest, err := s.Put("anchor-manifests", a)
		if err != nil {
			return empty, "", err
		}
		if frozen.RunID == "" {
			raw, err := jcs.Canonicalize(a)
			if err != nil {
				return empty, "", err
			}
			if err := probe.Write(s.Root, freeze, raw, true); err != nil {
				return empty, "", err
			}
		}
		if err := s.Publish(index, digest); err != nil {
			return empty, "", err
		}
		return a, digest, nil
	}
	return empty, "", nil
}

func anchorExclusion(model string, in inputs, cohort *probe.Report) string {
	switch {
	case !strings.EqualFold(model, "inkling-2-mini"):
		return "record is outside the declared Inkling-2-Mini baseline"
	case in.gate.Status != verdict.Pass || in.gate.Digest == nil:
		return "app gate did not verify a pass"
	case in.integrity.Status != "clear" && in.integrity.Status != "soft_only" || in.integrity.Digest == nil:
		return "integrity not verified clean or soft-only"
	case in.report == nil || in.report.Bundle != cohort.Bundle || in.mean == nil || in.mean.Sign() <= 0:
		return "positive verified probe mean for the cohort bundle unavailable"
	}
	observed, err := jcs.SHA256Key(in.report.Pins)
	expected, err2 := jcs.SHA256Key(cohort.Pins)
	if err != nil || err2 != nil || observed != expected {
		return "probe inputs differ from the cohort pins"
	}
	return ""
}

func anchorCandidates(runs, task string) ([]string, error) {
	systems, err := os.ReadDir(filepath.Join(runs, task))
	if err != nil {
		return nil, err
	}
	type entry struct {
		id string
		n  int64
	}
	var found []entry
	for _, system := range systems {
		if !system.IsDir() {
			continue
		}
		children, err := os.ReadDir(filepath.Join(runs, task, system.Name()))
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			id := strings.Join([]string{task, system.Name(), child.Name()}, "/")
			n, err := verdict.RunNumber(id)
			if child.IsDir() && err == nil {
				if _, err := os.Stat(filepath.Join(runs, id, "measurements.json")); err == nil {
					found = append(found, entry{id, n})
				} else if !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
			}
		}
	}
	slices.SortFunc(found, func(a, b entry) int {
		if a.n < b.n {
			return -1
		}
		if a.n > b.n {
			return 1
		}
		return strings.Compare(a.id, b.id)
	})
	ids := make([]string, 0, len(found))
	for _, e := range found {
		ids = append(ids, e.id)
	}
	return ids, nil
}
