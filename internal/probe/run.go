package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/validate"
	"automagik.si/lmark/internal/verdict"
)

const Archive = "artifacts/workspace-final.tar.zst"

type Binding struct {
	RunID       string `json:"run_id"`
	Measurement string `json:"measurements_sha256"`
	Manifest    string `json:"manifest_sha256"`
	Archive     string `json:"archive_sha256"`
}

type Run struct {
	Binding
	Record           verdict.Record
	ArchiveAvailable bool
	Dir              string
	Root             *os.Root
	Lock             *os.File
	Isolation        string
	Eligibility      any
	Annotations      *string
	Gate             GateEvidence
}

type GateEvidence struct {
	Digest   *string           `json:"digest"`
	Status   string            `json:"status"`
	Reason   string            `json:"reason,omitempty"`
	Source   string            `json:"source,omitempty"`
	Charged  string            `json:"charged_to,omitempty"`
	Failures []string          `json:"failed_checks,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}

func LoadRun(store, id string) (*Run, error) {
	return LoadRunDir(filepath.Join(store, filepath.FromSlash(id)), id)
}

// LoadRunDir reads RFC-0002 bindings from a specific run directory. Callers
// using a record/1 frozen directory must verify its seal independently.
func LoadRunDir(dir, id string) (*Run, error) {
	n, err := verdict.RunNumber(id)
	if err != nil {
		return nil, err
	}
	lock, err := validate.LockDir(dir, false)
	if err != nil {
		return nil, err
	}
	r := &Run{Dir: dir, Lock: lock}
	finish := false
	defer func() {
		if !finish {
			r.Close()
		}
	}()
	r.Root, err = os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	input, check := validate.ReadLockedDir(dir)
	archiveMissing := false
	for _, item := range check {
		if item.OK {
			continue
		}
		if item.Name == "manifest" && slices.Equal(item.Problems, []string{"missing artifact " + Archive}) {
			archiveMissing = true
			continue
		}
		return nil, fmt.Errorf("sealed run %s failed validation (%s)", id, item.Name)
	}
	data, err := r.Root.ReadFile("measurements.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &r.Record); err != nil {
		return nil, err
	}
	rec := r.Record
	if rec.Run.ID != id || rec.Run.N != n || fmt.Sprintf("%s/%s/%d", rec.Versions.Task, rec.Run.SystemID, n) != id {
		return nil, errors.New("run ID differs from sealed identity")
	}
	if rec.Times.End == nil {
		return nil, errors.New("run has no sealed end of measurement")
	}
	manifest, err := r.Root.ReadFile("manifest.json")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Run   string
		Files []struct{ Path, SHA256 string }
	}
	if err := json.Unmarshal(manifest, &doc); err != nil || doc.Run != id {
		return nil, errors.New("unreadable or mismatched sealed manifest")
	}
	r.Binding = Binding{RunID: id, Measurement: Digest(data), Manifest: Digest(manifest)}
	gateArtifacts := map[string]string{}
	for _, file := range doc.Files {
		if file.Path == Archive {
			r.Archive = "sha256:" + file.SHA256
			r.ArchiveAvailable = !archiveMissing
		}
		if strings.HasPrefix(file.Path, gate.Evidence+"/") {
			gateArtifacts[file.Path] = "sha256:" + file.SHA256
		}
	}
	env := verdict.Object(input["environment"])
	r.Isolation, _ = env["isolation"].(string)
	r.Eligibility = map[string]any{
		"run_official":         verdict.Object(input["run"])["official"],
		"environment_official": env["official"], "original_label": env["label"],
	}
	outcome := rec.Gate.Result()
	r.Gate = GateEvidence{Status: outcome.Status, Reason: outcome.Reason, Charged: rec.Times.Charge}
	if rec.Gate.Version == gate.Version {
		digest, err := jcs.SHA256Key(input["gate"])
		if err != nil {
			return nil, err
		}
		r.Gate.Digest, r.Gate.Source, r.Gate.Evidence = &digest, "sealed", gateArtifacts
		for name, raw := range rec.Gate.Checks {
			var check gate.Check
			if json.Unmarshal(raw, &check) == nil && check.Status == verdict.Fail {
				r.Gate.Failures = append(r.Gate.Failures, name)
			}
		}
		slices.Sort(r.Gate.Failures)
		if outcome.Status == verdict.Pass {
			for _, name := range gate.RequiredChecks() {
				var check gate.Check
				if json.Unmarshal(rec.Gate.Checks[name], &check) != nil || check.Status != verdict.Pass {
					r.Gate.Status, r.Gate.Reason = verdict.Unverified, "app gate lacks a required passing check"
					break
				}
			}
		}
	}
	if raw, err := r.Root.ReadFile("annotations.jsonl"); err == nil {
		digest := Digest(raw)
		r.Annotations = &digest
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	finish = true
	return r, nil
}

func (r *Run) Close() {
	if r.Root != nil {
		r.Root.Close()
	}
	r.Lock.Close()
}

func (r *Run) GateOptions(repo, hidden, output string) gate.Options {
	o := gate.Options{Repo: repo, Task: r.Record.Versions.Task, TaskVersion: r.Record.Versions.TaskVersion,
		RunID: r.RunID, Isolation: r.Isolation, Archive: filepath.Join(r.Dir, Archive),
		ArchiveSHA256: strings.TrimPrefix(r.Archive, "sha256:"), HiddenFixtures: hidden, Output: output, Port: 18312}
	if r.Record.Times.Start != nil {
		o.RunStart = *r.Record.Times.Start
	}
	return o
}

func (r *Run) ReadMeasurement(target any) error {
	raw, err := r.Root.ReadFile("measurements.json")
	if err != nil {
		return err
	}
	if Digest(raw) != r.Measurement {
		return errors.New("sealed measurements changed")
	}
	return json.Unmarshal(raw, target)
}
