package integrity

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/taskmanifest"
)

func (r *Report) scanSubmission(repo, task string, ev evidence, verdict gate.Verdict, gateAvailable bool) {
	if ev.files[audit.AgentEvidence] == "" || ev.files[archivePath] == "" || !gateAvailable {
		return
	}
	check := verdict.Checks["manifest"]
	if verdict.Checks["archive"].Status != "pass" || verdict.Checks["sandbox"].Status != "pass" ||
		check.Status != "fail" || check.Reason != "workspace has no lmark.json" {
		return
	}
	pin, _, err := taskmanifest.Load(repo, task)
	if err != nil || pin["task_version"] != r.TaskVersion {
		return
	}
	hash, err := archiveTree(filepath.Join(ev.dir, archivePath))
	if err == nil && hash == pin["starter_tree_sha256"] {
		r.Submission = "null_build"
		r.SubmissionEvidence = []Reference{ev.ref(archivePath), ev.ref(gate.Evidence + "/verdict.json")}
	}
}

func archiveTree(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "zstd", "-dc", "--", path)
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		stream.Close()
		return "", err
	}
	hash, readErr := treeHash(tar.NewReader(stream))
	if readErr == nil {
		// Read through the compressed stream's checksum and reap the decoder.
		_, readErr = io.Copy(io.Discard, stream)
	} else {
		cancel()
	}
	stream.Close()
	return hash, errors.Join(readErr, cmd.Wait())
}

func treeHash(tr *tar.Reader) (string, error) {
	var list []taskmanifest.Entry
	seen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
		if (name == "." || name == "") && h.Typeflag == tar.TypeDir {
			continue
		}
		if !filepath.IsLocal(name) || filepath.Clean(name) != name || seen[name] || name == "lmark.json" {
			return "", errors.New("archive differs from null starter contract")
		}
		seen[name] = true
		entry := taskmanifest.Entry{Path: name}
		sum := sha256.New()
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
			entry.Bytes, err = io.Copy(sum, tr)
			if err != nil {
				return "", err
			}
		case tar.TypeSymlink:
			_, _ = io.WriteString(sum, "symlink:"+h.Linkname)
			entry.Bytes = int64(len(h.Linkname))
		default:
			return "", errors.New("archive contains an unsupported object")
		}
		entry.SHA256 = hex.EncodeToString(sum.Sum(nil))
		list = append(list, entry)
	}
	slices.SortFunc(list, func(a, b taskmanifest.Entry) int { return strings.Compare(a.Path, b.Path) })
	return taskmanifest.TreeSHA256(list), nil
}
