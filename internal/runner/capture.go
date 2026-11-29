package runner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/taskmanifest"
	"automagik.si/lmark/internal/validate"
)

func (st *State) captureRun() string {
	if st.RecordCapture {
		return st.RunID
	}
	return ""
}

func captureMounts(repo, hidden string) []string {
	if hidden == "" {
		hidden = filepath.Join(taskmanifest.MainCheckout(), "tasks", "01-viewer", "hidden", "fixtures")
	}
	mounts := []string{hidden}
	if _, lock, err := taskmanifest.Load(repo, "01-viewer"); err == nil {
		for _, name := range []string{"node", "chromium"} {
			pin, _ := lock[name].(map[string]any)
			path, _ := pin["path"].(string)
			if suffix, ok := strings.CutPrefix(path, "~/"); ok {
				home, _ := os.UserHomeDir()
				path = filepath.Join(home, suffix)
			}
			mounts = append(mounts, path)
		}
	}
	return mounts
}

func recordVerifierPath(path string) string {
	if path == "" {
		path = os.Getenv("LMARK_VERIFIER_ROOT")
	}
	if path == "" {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".local/share/lmark/verifier")
	}
	return path
}

func openRecordVerifier(path, repo, hidden string) (*probe.Store, error) {
	return probe.OpenStore(recordVerifierPath(path), repo, Store(), JailRoot(), captureMounts(repo, hidden)...)
}

func (r *Runner) VerifyRecord(root, run string) record.Verification {
	if _, err := os.Stat(recordVerifierPath(root)); err != nil {
		return record.Verification{Run: run, Reasons: []string{"verifier_root_unavailable"}}
	}
	store, err := openRecordVerifier(root, r.Repo, gate.HiddenPath())
	if err != nil {
		return record.Verification{Run: run, Reasons: []string{"verifier_root_unavailable"}}
	}
	defer store.Close()
	return record.Verify(store.Path, run)
}

func (r *Runner) checkCaptureLocations(dir string, st *State, hidden string) error {
	mounts := captureMounts(r.Repo, hidden)
	for _, m := range (jail.Jail{Root: st.JailRoot, Toolchain: st.Toolchain}).Mounts() {
		if m.Kind == "rw" || m.Kind == "ro" || m.Kind == "mask" {
			mounts = append(mounts, m.Source)
		}
	}
	spool, err := probe.OpenStore(dir, r.Repo, "", JailRoot(), mounts...)
	if err != nil {
		return err
	}
	spool.Close()
	store, err := probe.OpenStore(recordVerifierPath(""), r.Repo, Store(), JailRoot(), mounts...)
	if err != nil {
		return err
	}
	store.Close()
	return nil
}

func (r *Runner) prepareCapture(dir string, st *State) error {
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	if err := r.checkCaptureLocations(dir, st, gate.HiddenPath()); err != nil {
		return err
	}
	verifier, err := openRecordVerifier("", r.Repo, gate.HiddenPath())
	if err != nil {
		return err
	}
	defer verifier.Close()
	if err := record.SetupSigning(verifier.Path); err != nil {
		return err
	}
	return record.Init(dir)
}

func (r *Runner) publishSeal(dir string, st *State, measurements map[string]any) error {
	verifier, err := openRecordVerifier("", r.Repo, gate.HiddenPath())
	if err != nil {
		return err
	}
	defer verifier.Close()
	return record.Publish(verifier.Path, dir, st.RunID, measurements)
}

func (r *Runner) retrySeal(dir string, st *State, redo bool) (validate.Result, bool, error) {
	verifier, err := openRecordVerifier("", r.Repo, gate.HiddenPath())
	if err != nil {
		return nil, false, err
	}
	defer verifier.Close()
	exists, err := record.HasRevision(verifier.Path, st.RunID)
	if err != nil {
		return nil, false, err
	}
	if exists {
		if redo {
			return nil, true, errors.New("a sealed run cannot be recorded again")
		}
		return nil, false, nil
	}
	if redo {
		return nil, false, nil
	}
	measurements, res := validate.ReadLockedDir(dir)
	if !res.OK() || measurements["preview"] != nil {
		return res, true, errors.New("unsealed original measurements are invalid or have been updated by preview")
	}
	return res, true, record.Publish(verifier.Path, dir, st.RunID, measurements)
}
