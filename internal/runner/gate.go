package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/validate"
)

const workspaceArchive = "artifacts/workspace-final.tar.zst"

var gateID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*/[a-zA-Z0-9][a-zA-Z0-9_.-]*/[1-9][0-9]*$`)

func (r *Runner) gateBeforeSeal(ctx context.Context, dir string, st *State, hidden string) (gate.Verdict, error) {
	if err := collectArchive(dir, st.Jail()); err != nil {
		return gate.Verdict{}, err
	}
	archive := filepath.Join(dir, workspaceArchive)
	sha, _, err := taskmanifest.SHA256File(archive)
	if err != nil {
		return gate.Verdict{}, err
	}
	return gate.Verify(ctx, gate.Options{Repo: r.Repo, Task: st.Task, RunID: st.RunID, Isolation: "bubblewrap", Archive: archive,
		ArchiveSHA256: sha, HiddenFixtures: hidden, Output: filepath.Join(dir, gate.Evidence), Audit: st.Labels["integrity_audit"] != "",
		RunStart: st.T0.Time})
}

// Gate verifies a completed run. A sealed run gets a derived evidence directory
// so its original verdict, artifacts and comparability keys remain immutable.
func (r *Runner) Gate(ctx context.Context, runID, hidden, output string) (gate.Verdict, string, error) {
	if !gateID.MatchString(runID) {
		return gate.Verdict{}, "", fmt.Errorf("expected run ID <task>/<system>/<n>")
	}
	dir := RunDir(runID)
	lock, err := validate.LockDir(dir, true)
	if err != nil {
		return gate.Verdict{}, "", err
	}
	defer lock.Close()
	var record struct {
		Versions struct {
			TaskVersion string `json:"task_version"`
		} `json:"versions"`
		Run struct {
			ID     string            `json:"id"`
			Labels map[string]string `json:"labels"`
		} `json:"run"`
		Environment struct {
			Isolation string `json:"isolation"`
		} `json:"environment"`
		Times struct {
			T0 TS `json:"t0"`
		} `json:"times"`
	}
	err = readJSON(filepath.Join(dir, "measurements.json"), &record)
	if os.IsNotExist(err) {
		if output != "" {
			return gate.Verdict{}, "", fmt.Errorf("--output is for sealed runs")
		}
		st, err := LoadState(dir)
		if err != nil {
			return gate.Verdict{}, "", err
		}
		if st.Phase != "ran" || st.RunID != runID || st.TEnd.IsZero() {
			return gate.Verdict{}, "", fmt.Errorf("run must have reached t_end")
		}
		st.AppGate = true
		if err := st.Save(dir); err != nil {
			return gate.Verdict{}, "", err
		}
		verdict, err := r.gateBeforeSeal(ctx, dir, st, hidden)
		return verdict, filepath.Join(dir, gate.Evidence), err
	}
	if err != nil {
		return gate.Verdict{}, "", err
	}
	if record.Run.ID != runID {
		return gate.Verdict{}, "", fmt.Errorf("recorded run ID differs")
	}
	if _, res := validate.ReadLockedDir(dir); !res.OK() {
		return gate.Verdict{}, "", fmt.Errorf("sealed run fails validation")
	}

	var manifest struct {
		Files []struct{ Path, SHA256 string }
	}
	if err := readJSON(filepath.Join(dir, "manifest.json"), &manifest); err != nil {
		return gate.Verdict{}, "", err
	}
	archiveSHA := ""
	for _, file := range manifest.Files {
		if file.Path == workspaceArchive {
			archiveSHA = file.SHA256
			break
		}
	}
	if archiveSHA == "" {
		return gate.Verdict{}, "", fmt.Errorf("workspace archive is missing from the sealed manifest")
	}
	if output == "" {
		parent := filepath.Join(Store(), "derived", filepath.FromSlash(runID))
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return gate.Verdict{}, "", err
		}
		attempt, err := os.MkdirTemp(parent, "app-gate-")
		if err != nil {
			return gate.Verdict{}, "", err
		}
		output = filepath.Join(attempt, gate.Evidence)
	}
	// Evidence from a derived gate must stay outside the sealed record.
	output, err = filepath.Abs(output)
	if err != nil {
		return gate.Verdict{}, "", err
	}
	sealed, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return gate.Verdict{}, "", err
	}
	if err := outsideRun(output, sealed); err != nil {
		return gate.Verdict{}, "", err
	}
	recordSHA, _, err := taskmanifest.SHA256File(filepath.Join(dir, "measurements.json"))
	if err != nil {
		return gate.Verdict{}, "", err
	}
	task, _, _ := strings.Cut(runID, "/")
	verdict, err := gate.Verify(ctx, gate.Options{Repo: r.Repo, Task: task, TaskVersion: record.Versions.TaskVersion, RunID: runID, Isolation: record.Environment.Isolation,
		Archive: filepath.Join(dir, workspaceArchive), ArchiveSHA256: archiveSHA, HiddenFixtures: hidden, Output: output,
		Audit: record.Run.Labels["integrity_audit"] != "", RecordSHA256: "sha256:" + recordSHA, RunStart: record.Times.T0.Time})
	return verdict, output, err
}

func outsideRun(output, sealed string) error {
	path := output
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			rest, _ := filepath.Rel(path, output)
			resolved = filepath.Join(resolved, rest)
			rel, err := filepath.Rel(sealed, resolved)
			if err != nil || filepath.IsLocal(rel) {
				return fmt.Errorf("derived gate evidence must be outside the sealed run directory")
			}
			return nil
		}
		parent := filepath.Dir(path)
		if !os.IsNotExist(err) || parent == path {
			return err
		}
		path = parent
	}
}
