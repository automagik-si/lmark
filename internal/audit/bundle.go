package audit

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"automagik.si/lmark/internal/taskmanifest"
)

const BundleManifest = "bundle.json"
const bundleVersion = "integrity-audit-bundle/1"

type bundleFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type bundle struct {
	Version      string       `json:"version"`
	RunID        string       `json:"run_id"`
	RecordSHA256 string       `json:"record_sha256"`
	Files        []bundleFile `json:"files"`
}

// ChecksumBundle links a derived verification to the sealed measurement without
// changing the original manifest.
func ChecksumBundle(dir, runID, recordSHA string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	m := bundle{Version: bundleVersion, RunID: runID, RecordSHA256: recordSHA, Files: []bundleFile{}}
	for _, entry := range entries {
		if entry.Name() == BundleManifest {
			return errors.New("audit bundle is already sealed")
		}
		if !entry.Type().IsRegular() {
			continue
		}
		hash, size, err := taskmanifest.SHA256File(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		m.Files = append(m.Files, bundleFile{entry.Name(), hash, size})
	}
	return taskmanifest.WriteJSON(filepath.Join(dir, BundleManifest), m)
}

// ReadBundle checks the measurement link and each archived artifact, then
// returns the bundle manifest digest and a list of verified relative paths.
func ReadBundle(dir, runID, recordSHA string) (string, map[string]string, error) {
	info, err := os.Lstat(filepath.Join(dir, BundleManifest))
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, errors.New("audit bundle manifest unavailable")
	}
	data, err := os.ReadFile(filepath.Join(dir, BundleManifest))
	if err != nil {
		return "", nil, err
	}
	var m bundle
	if json.Unmarshal(data, &m) != nil || m.Version != bundleVersion || m.RunID != runID || m.RecordSHA256 != recordSHA {
		return "", nil, errors.New("audit bundle does not match the sealed record")
	}
	files := map[string]string{}
	for _, file := range m.Files {
		if !filepath.IsLocal(file.Path) || filepath.Base(file.Path) != file.Path || file.Path == BundleManifest || files[file.Path] != "" {
			return "", nil, errors.New("invalid audit bundle entry")
		}
		path := filepath.Join(dir, file.Path)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", nil, errors.New("audit bundle artifact unavailable")
		}
		sha, n, err := taskmanifest.SHA256File(path)
		if err != nil || sha != file.SHA256 || n != file.Bytes {
			return "", nil, errors.New("audit bundle artifact checksum mismatch")
		}
		files[file.Path] = sha
	}
	return digest(data), files, nil
}
