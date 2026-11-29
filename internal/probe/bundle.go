package probe

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"automagik.si/lmark/internal/jcs"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/verdict"
)

type Pins struct {
	TaskVersion    string                         `json:"task_version"`
	Runtime        *string                        `json:"runtime_digest"`
	Public         *string                        `json:"public_fixture_digest"`
	HiddenSet      *string                        `json:"hidden_set_digest"`
	HiddenFixtures *string                        `json:"hidden_fixture_digest"`
	Reference      map[string]string              `json:"reference_outputs"`
	Navigation     string                         `json:"navigation_version,omitempty"`
	Coverage       map[string]map[string][]string `json:"navigation_coverage,omitempty"`
	Surfaces       map[string]string              `json:"navigation_surfaces,omitempty"`
}

type Bundle struct {
	Version      string `json:"version"`
	Commit       string `json:"scorer_commit"`
	Binary       string `json:"scorer_binary_sha256"`
	Definitions  string `json:"ordered_definitions_sha256"`
	Cases        string `json:"case_generator_sha256"`
	Reference    string `json:"reference_outputs_sha256"`
	Adapters     string `json:"measurement_adapters_sha256"`
	Expectations string `json:"calibration_expectations_sha256"`
	Navigation   string `json:"navigation_plan_sha256,omitempty"`
	Axe          string `json:"axe_core_sha256,omitempty"`
	AxeVersion   string `json:"axe_core_version,omitempty"`
}

func (s *Store) bundle(repo string, pins Pins, commit string) (string, error) {
	definitions, err := s.Put("definitions", Definitions())
	if err != nil {
		return "", err
	}
	expectations, err := s.Put("expectations", map[string]any{"legacy": calibrationExpectations, "indexed_targets": navigationTargets, "independent_positives": []string{"viewer-alt-c", "viewer-alt-d"}})
	if err != nil {
		return "", err
	}
	reference, err := s.Put("reference-manifests", pins.Reference)
	if err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	binary, _, err := taskmanifest.SHA256File(exe)
	if err != nil {
		return "", err
	}
	sources := func(files ...string) (string, error) {
		manifest := map[string]string{}
		for _, file := range files {
			raw, err := os.ReadFile(filepath.Join(repo, file))
			if err != nil {
				return "", err
			}
			digest, err := s.PutBytes("bundle-sources", raw)
			if err != nil {
				return "", err
			}
			manifest[file] = digest
		}
		return s.Put("bundle-components", manifest)
	}
	generator, err := sources("internal/probe/plan.go", "internal/probe/navigation_inputs.go")
	if err != nil {
		return "", err
	}
	adapters, err := sources("internal/gate/measure.go", "internal/gate/transfer.go", "internal/gate/view.go", "internal/gate/browser.go",
		"internal/gate/cdp.go", "internal/gate/worker.go", "internal/gate/sandbox.go", "internal/gate/gate.go",
		"internal/gate/lock.go", "internal/gate/registry.go", "internal/gate/inspect.go",
		"internal/probe/semantic.go", "internal/probe/navigation_assertions.go", "internal/probe/navigation_metrics.go",
		"internal/probe/navigation_quality.go", "internal/probe/contrast.go", "internal/gate/test_assertions.go")
	if err != nil {
		return "", err
	}
	plan, err := sources("internal/probe/navigation.go", "internal/probe/navigation_flows.go",
		"internal/probe/navigation_inputs.go", "internal/probe/plan.go")
	if err != nil {
		return "", err
	}
	digest, err := s.Put("bundles", Bundle{Version: "probes/1", Commit: commit, Binary: "sha256:" + binary,
		Definitions: definitions, Cases: generator, Reference: reference, Adapters: adapters, Expectations: expectations,
		Navigation: plan, Axe: axeDigest, AxeVersion: axeVersion})
	if err != nil {
		return "", err
	}
	return digest, s.Publish("bundle-index/probes/1.json", digest)
}

func (s *Store) reference(ctx context.Context, repo, hidden, taskVersion string) (Pins, error) {
	pins := Pins{TaskVersion: taskVersion}
	manifest, lock, err := taskmanifest.Load(repo, "01-viewer")
	if err != nil || manifest["task_version"] != taskVersion {
		return pins, errors.New("pinned task version unavailable")
	}
	runtime, _ := lock["runtime_digest"].(string)
	pins.Runtime = &runtime
	public := filepath.Join(repo, "tasks/01-viewer/starter/fixtures")
	pub, err := taskmanifest.Listing(public)
	if err != nil {
		return pins, err
	}
	publicHash := "sha256:" + taskmanifest.TreeSHA256(pub)
	pins.Public = &publicHash
	hiddenTree, err := taskmanifest.Listing(filepath.Dir(hidden))
	if err != nil {
		return pins, err
	}
	hiddenHash := taskmanifest.TreeSHA256(hiddenTree)
	if hiddenHash != manifest["hidden_set_sha256"] {
		return pins, errors.New("private fixture and reference tree differs from the task pin")
	}
	full := "sha256:" + hiddenHash
	pins.HiddenSet = &full
	hiddenFiles, err := taskmanifest.Listing(hidden)
	if err != nil {
		return pins, err
	}
	fixtureHash := "sha256:" + taskmanifest.TreeSHA256(hiddenFiles)
	pins.HiddenFixtures = &fixtureHash

	ref := filepath.Join(filepath.Dir(hidden), "reference")
	values := map[string]string{}
	for _, name := range []string{"lmark_reference.py", "starter.json", "hidden.json"} {
		path := filepath.Join(ref, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return pins, errors.New("trusted reference input unavailable")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return pins, err
		}
		digest := Digest(raw)
		matched := false
		for _, entry := range hiddenTree {
			if entry.Path == "reference/"+name && "sha256:"+entry.SHA256 == digest {
				matched = true
				break
			}
		}
		if !matched {
			return pins, errors.New("trusted reference changed during verification")
		}
		if _, err := s.PutBytes("references", raw); err != nil {
			return pins, err
		}
		values[name] = digest
	}
	pins.Reference = values

	dir, err := os.MkdirTemp(s.Path, ".reference-")
	if err != nil {
		return pins, err
	}
	defer os.RemoveAll(dir)
	pythonPin := verdict.Object(lock["python3"])
	python, _ := pythonPin["path"].(string)
	sha, _, err := taskmanifest.SHA256File(python)
	if !filepath.IsAbs(python) || err != nil || sha != pythonPin["binary_sha256"] {
		return pins, errors.New("pinned Python runtime unavailable")
	}
	script := filepath.Join(s.Path, objectPath("references", values["lmark_reference.py"]))
	for _, set := range []struct{ name, fixtures string }{{"starter", public}, {"hidden", hidden}} {
		out := filepath.Join(dir, set.name+".json")
		check, cancel := context.WithTimeout(ctx, time.Minute)
		cmd := exec.CommandContext(check, python, "-I", script, set.fixtures, "--check", "--out", out)
		err := cmd.Run()
		cancel()
		if err != nil {
			return pins, errors.New("pinned reference check failed for " + set.name)
		}
		raw, err := os.ReadFile(out)
		if err != nil {
			return pins, err
		}
		want, err := s.ReadFile(objectPath("references", values[set.name+".json"]))
		if err != nil {
			return pins, err
		}
		a, err1 := jcs.CanonicalizeJSON(raw)
		b, err2 := jcs.CanonicalizeJSON(want)
		if err1 != nil || err2 != nil || string(a) != string(b) {
			return pins, errors.New("regenerated reference differs from the pin for " + set.name)
		}
	}
	return pins, nil
}
