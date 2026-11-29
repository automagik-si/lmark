package scrub

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/probe"
)

const verifyOutputLimit = 1 << 20

type verification struct {
	Run        string   `json:"run"`
	Revision   string   `json:"revision"`
	Sandbox    string   `json:"sandbox"`
	Reasons    []string `json:"reasons"`
	SealSHA256 string   `json:"seal_sha256"`
}

type verifyBuffer struct{ bytes.Buffer }

func (b *verifyBuffer) Write(p []byte) (int, error) {
	if len(p) > verifyOutputLimit-b.Len() {
		return 0, errors.New("offline verification output exceeds its limit")
	}
	return b.Buffer.Write(p)
}

func runOfflineVerify(ctx context.Context, binary, verifier, runID string) (verification, error) {
	var v verification
	out := new(verifyBuffer)
	cmd := exec.CommandContext(ctx, binary, "verify", "--verifier-root", verifier, runID)
	cmd.Stdout = out
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil || ctx.Err() != nil || decodeJSON(out.Bytes(), &v, true) != nil ||
		v.Run != runID || v.Reasons == nil || len(v.Reasons) != 0 ||
		!digestRE.MatchString(v.Revision) || !digestRE.MatchString(v.SealSHA256) {
		return verification{}, errors.New("offline verifier did not confirm the source seal")
	}
	return v, nil
}

// OfflineVerifier resolves the RFC-0016 frozen revision and delegates its
// signature and chain verification to the local lmark verify command.
func OfflineVerifier(binary string, verifier *probe.Store, runID string) VerifySeal {
	return func(ctx context.Context, runDir string) (VerifiedSeal, error) {
		id := runID
		if id == "" {
			root, err := os.OpenRoot(runDir)
			if err != nil {
				return VerifiedSeal{}, err
			}
			b, err := readFile(root, "measurements.json", maxFile)
			root.Close()
			var measurements struct {
				Run struct {
					ID string `json:"id"`
				} `json:"run"`
			}
			if err != nil || decodeJSON(b, &measurements, false) != nil {
				return VerifiedSeal{}, errors.New("run identity could not be read")
			}
			id = measurements.Run.ID
		}
		if !integrity.ValidRunID(id) {
			return VerifiedSeal{}, errors.New("invalid source run identity")
		}
		relative := "record-v1/" + id + "/sealed"
		parts := strings.Split(relative, "/")
		for i := range parts {
			info, err := verifier.Lstat(strings.Join(parts[:i+1], "/"))
			if errors.Is(err, fs.ErrNotExist) {
				return VerifiedSeal{}, nil
			}
			if err != nil || !info.IsDir() {
				return VerifiedSeal{}, errors.New("frozen revision path is unconfined")
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		confirmed, err := runOfflineVerify(ctx, binary, verifier.Path, id)
		if err != nil {
			return VerifiedSeal{}, err
		}
		// Read the exact seal verified by lmark and bind its source hashes
		// to the copy the scrubber actually opens.
		raw, err := readFile(verifier.Root, relative+"/seal.json", verifyOutputLimit)
		var seal struct {
			Version      string `json:"version"`
			Run          string `json:"run"`
			Sandbox      string `json:"sandbox"`
			Measurements string `json:"measurements_sha256"`
			Manifest     string `json:"manifest_sha256"`
		}
		if err != nil || digest(raw) != confirmed.SealSHA256 || decodeJSON(raw, &seal, false) != nil ||
			seal.Version != "record/1" || seal.Run != id || seal.Sandbox != confirmed.Sandbox ||
			!digestRE.MatchString("sha256:"+seal.Measurements) || !digestRE.MatchString("sha256:"+seal.Manifest) {
			return VerifiedSeal{}, errors.New("frozen seal changed or is unreadable")
		}
		return VerifiedSeal{
			Directory: filepath.Join(verifier.Path, filepath.FromSlash(relative)),
			Digest:    confirmed.SealSHA256, Revision: confirmed.Revision,
			Measurements: "sha256:" + seal.Measurements, Manifest: "sha256:" + seal.Manifest,
		}, nil
	}
}
