package preview

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"automagik.si/lmark/internal/session"
	"automagik.si/lmark/internal/validate"
)

var bodyTag = regexp.MustCompile(`(?i)<body(?:\s[^>]*)?>`)

func exportSession(ctx context.Context, dir, scratch, omp string, nullAgent bool) ([]byte, error) {
	if nullAgent {
		return nil, errors.New("null agent has no omp session")
	}
	files := session.Find(filepath.Join(dir, "artifacts/sessions"))
	if len(files.Main) == 0 {
		return nil, errors.New("no main omp session was recorded")
	}
	path := filepath.Join(scratch, "session.html")
	cmd := exec.CommandContext(ctx, omp, "--export", files.Main[len(files.Main)-1], path)
	cmd.Dir = scratch
	cmd.Env = []string{"HOME=" + scratch, "TMPDIR=" + scratch, "PATH=/usr/bin:/bin"}
	if err := cmd.Run(); err != nil {
		return nil, errors.New("omp could not export the recorded session")
	}
	page, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	tag := bodyTag.FindIndex(page)
	if tag == nil {
		return nil, errors.New("omp export has no HTML body")
	}
	label := []byte(`<div role="note" style="position:fixed;z-index:2147483647;right:1rem;bottom:1rem;background:#fff;color:#222;padding:.6rem 1rem;border:1px solid #555;border-radius:.3rem;font:600 14px system-ui">` +
		validate.JailLabel + "</div>")
	return bytes.Join([][]byte{page[:tag[1]], label, page[tag[1]:]}, nil), nil
}
