package preview

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/validate"
)

type commandResult struct {
	Exit    *int     `json:"exit"`
	Seconds *float64 `json:"s"`
}

type serveResult struct {
	Started bool     `json:"started"`
	Status  *int     `json:"entry_status"`
	Seconds *float64 `json:"s"`
}

type result struct {
	Run            string        `json:"run"`
	Config         configCheck   `json:"lmark_json"`
	Install        commandResult `json:"install"`
	Build          commandResult `json:"build"`
	Serve          serveResult   `json:"serve"`
	SiteURL        *string       `json:"site_url"`
	SessionURL     *string       `json:"session_url"`
	SessionReason  string        `json:"session_reason"`
	FirstOwnerOpen *string       `json:"first_owner_open"`
	Logs           []string      `json:"logs"`
	Terminal       string        `json:"terminal"`
	Error          string        `json:"error"`
}

type gateCheck struct {
	Version string          `json:"version"`
	Passed  bool            `json:"passed"`
	Checks  map[string]bool `json:"checks"`
}

func (r result) gate() gateCheck {
	checks := map[string]bool{
		"lmark_json.valid":   r.Config.Valid,
		"install.exit":       r.Install.Exit != nil && *r.Install.Exit == 0,
		"build.exit":         r.Build.Exit != nil && *r.Build.Exit == 0,
		"serve.started":      r.Serve.Started,
		"serve.entry_status": r.Serve.Status != nil && *r.Serve.Status == 200,
	}
	passed := true
	for _, ok := range checks {
		passed = passed && ok
	}
	return gateCheck{Version: "preview-check/1", Passed: passed, Checks: checks}
}

func readJSON[T any](path string) (T, error) {
	var v T
	data, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	err = d.Decode(&v)
	return v, err
}

func prepareFile(path string, data []byte, mode fs.FileMode) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".lmark-preview-")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func replaceFile(path string, data []byte, mode fs.FileMode) error {
	tmp, err := prepareFile(path, data, mode)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, path)
}

func writeJSON(path string, v any, mode fs.FileMode) error {
	data, err := taskmanifest.MarshalJSON(v)
	if err != nil {
		return err
	}
	return replaceFile(path, data, mode)
}

// withWritable allows atomic replacements in a recorded run and restores its original directory mode.
func withWritable(dir string, fn func() error) (err error) {
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	mode := st.Mode().Perm()
	if mode&0o200 == 0 {
		if err := os.Chmod(dir, mode|0o200); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, os.Chmod(dir, mode)) }()
	}
	return fn()
}

func makeStage(dir string) (stage string, err error) {
	parent := filepath.Join(dir, "superseded")
	err = withWritable(dir, func() error { return os.MkdirAll(parent, 0o700) })
	if err != nil {
		return "", err
	}
	err = withWritable(parent, func() error {
		stage, err = os.MkdirTemp(parent, "preview-")
		return err
	})
	return stage, err
}

func writeState(dir string, r result) error {
	return withWritable(dir, func() error {
		return writeJSON(filepath.Join(dir, "preview.json"), r, 0o600)
	})
}

func newRecord(dir, logs string, r result, live bool) (measurements, manifest []byte, err error) {
	mpath := filepath.Join(dir, "manifest.json")
	m, err := readJSON[map[string]any](mpath)
	if err != nil {
		return nil, nil, err
	}
	files, _ := m["files"].([]any)
	files = slices.DeleteFunc(files, func(v any) bool {
		f, _ := v.(map[string]any)
		p, _ := f["path"].(string)
		return p == "preview.json" || strings.HasPrefix(p, previewArtifacts+"/")
	})
	for _, p := range r.Logs {
		base := filepath.Base(p)
		if live && (base == "serve.log" || base == "access.log") {
			continue
		}
		h, size, err := taskmanifest.SHA256File(filepath.Join(logs, base))
		if err != nil {
			return nil, nil, err
		}
		files = append(files, map[string]any{"path": p, "sha256": h, "bytes": size, "kind": "preview-log"})
	}
	m["files"] = files
	manifest, err = taskmanifest.MarshalJSON(m)
	if err != nil {
		return nil, nil, err
	}
	record, err := readJSON[map[string]any](filepath.Join(dir, "measurements.json"))
	if err != nil {
		return nil, nil, err
	}
	snapshot, err := taskmanifest.MarshalJSON(r)
	if err != nil {
		return nil, nil, err
	}
	var preview map[string]any
	if err := json.Unmarshal(snapshot, &preview); err != nil {
		return nil, nil, err
	}
	record["preview"] = preview
	existingGate, _ := record["gate"].(map[string]any)
	appGate := existingGate["version"] == gate.Version
	if !appGate {
		record["gate"] = r.gate()
	}
	sum := sha256.Sum256(manifest)
	record["manifest_sha256"] = hex.EncodeToString(sum[:])

	missing, _ := record["missing"].([]any)
	missing = slices.DeleteFunc(missing, func(item any) bool {
		m, _ := item.(map[string]any)
		f, _ := m["field"].(string)
		return f == "preview" || strings.HasPrefix(f, "preview.") || !appGate && (f == "gate" || strings.HasPrefix(f, "gate."))
	})
	for _, field := range validate.NullPaths(preview) {
		reason := "preview phase did not reach this measurement"
		switch field {
		case "session_url":
			reason = r.SessionReason
		case "first_owner_open":
			reason = "no request to the site had been recorded at this snapshot"
		case "site_url":
			reason = "the site was not started"
		}
		missing = append(missing, map[string]any{"field": "preview." + field, "reason": reason})
	}
	record["missing"] = missing
	measurements, err = taskmanifest.MarshalJSON(record)
	return measurements, manifest, err
}

// publish replaces the previous attempt's logs at startup and includes all finished logs at shutdown.
// Validator readers hold the same lock around the record pair and its artifacts.
func publish(dir, stage string, r result, live bool) error {
	lock, err := validate.LockDir(dir, true)
	if err != nil {
		return err
	}
	defer lock.Close()

	logs := filepath.Join(dir, previewArtifacts)
	if stage != "" {
		logs = stage
	}
	measurements, manifest, err := newRecord(dir, logs, r, live)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "manifest.json")
	oldManifest, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	state, err := taskmanifest.MarshalJSON(r)
	if err != nil {
		return err
	}
	return withWritable(dir, func() error {
		statePath := filepath.Join(dir, "preview.json")
		stateTmp, err := prepareFile(statePath, state, 0o600)
		if err != nil {
			return err
		}
		defer os.Remove(stateTmp)
		measurementsPath := filepath.Join(dir, "measurements.json")
		measurementsTmp, err := prepareFile(measurementsPath, measurements, 0o444)
		if err != nil {
			return err
		}
		defer os.Remove(measurementsTmp)

		var undoLogs func() error
		if stage != "" {
			undoLogs, err = placeLogs(dir, stage)
			if err != nil {
				return err
			}
		}
		if err := replaceFile(path, manifest, 0o444); err != nil {
			if undoLogs != nil {
				err = errors.Join(err, undoLogs())
			}
			return err
		}
		if err := os.Rename(measurementsTmp, measurementsPath); err != nil {
			err = errors.Join(err, replaceFile(path, oldManifest, 0o444))
			if undoLogs != nil {
				err = errors.Join(err, undoLogs())
			}
			return err
		}
		return os.Rename(stateTmp, statePath)
	})
}

func placeLogs(dir, stage string) (undo func() error, err error) {
	target := filepath.Join(dir, previewArtifacts)
	parent := filepath.Dir(stage)
	aside := stage + "-previous"
	operate := func(fn func() error) error {
		return withWritable(filepath.Dir(target), func() error { return withWritable(parent, fn) })
	}
	hadPrevious := false
	err = operate(func() error {
		err := renamePreviewDir(target, aside)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		hadPrevious = err == nil
		if err := renamePreviewDir(stage, target); err != nil {
			if hadPrevious {
				err = errors.Join(err, renamePreviewDir(aside, target))
			}
			return err
		}
		return nil
	})
	return func() error {
		return operate(func() error {
			err := renamePreviewDir(target, stage)
			if hadPrevious {
				err = errors.Join(err, renamePreviewDir(aside, target))
			}
			return err
		})
	}, err
}

// Moving a directory to a new parent also changes its ".." entry. Keep its
// original mode on the same inode, even when the previous attempt was sealed.
func renamePreviewDir(from, to string) (err error) {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	mode := st.Mode().Perm()
	if mode&0o200 == 0 {
		if err := f.Chmod(mode | 0o200); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, f.Chmod(mode)) }()
	}
	return os.Rename(from, to)
}

func sealLogs(dir string, r result) error {
	for _, p := range r.Logs {
		if err := os.Chmod(filepath.Join(dir, p), 0o444); err != nil {
			return fmt.Errorf("seal %s: %w", p, err)
		}
	}
	return os.Chmod(filepath.Join(dir, previewArtifacts), 0o555)
}
