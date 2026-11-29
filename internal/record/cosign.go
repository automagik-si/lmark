package record

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const cosignVersion = "v3.1.2"
const signingConfig = `{"mediaType":"application/vnd.dev.sigstore.signingconfig.v0.2+json","rekorTlogConfig":{},"tsaConfig":{}}`
const trustedRoot = `{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`
const signature = "seal.sigstore.json"
const sealFile = "seal.json"
const keyName = "record-key-v1"

type signer struct {
	binary      string
	dir         string
	fingerprint string
}

func cosignBinary() (string, error) {
	bin, err := exec.LookPath("cosign")
	if err != nil {
		return "", errors.New("pinned cosign is unavailable")
	}
	bin, err = filepath.Abs(bin)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version", "--json")
	cmd.Env = []string{}
	raw, err := cmd.Output()
	var version struct{ GitVersion string }
	if err != nil || json.Unmarshal(raw, &version) != nil || version.GitVersion != cosignVersion {
		return "", errors.New("record/1 requires cosign " + cosignVersion)
	}
	return bin, nil
}

func publicKey(dir string) (string, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return "", errors.New("trusted key directory is missing or is not mode 0700")
	}
	path := filepath.Join(dir, "cosign.pub")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return "", errors.New("trusted public key is missing or is not private")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("trusted public key is unreadable")
	}
	block, rest := pem.Decode(data)
	if block == nil || len(rest) != 0 || block.Type != "PUBLIC KEY" {
		return "", errors.New("invalid trusted public key")
	}
	if _, err := x509.ParsePKIXPublicKey(block.Bytes); err != nil {
		return "", errors.New("invalid trusted public key")
	}
	return digest(block.Bytes), nil
}

// SetupSigning provisions a local encrypted cosign key pair. Verification
// never provisions or imports trust from a run bundle.
func SetupSigning(root string) error {
	bin, err := cosignBinary()
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(root, ".record-key.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := flock(lock); err != nil {
		return err
	}
	dir := filepath.Join(root, keyName)
	if _, err := os.Lstat(dir); err == nil {
		if _, err := publicKey(dir); err != nil {
			return err
		}
		for _, name := range []string{"cosign.key", "password"} {
			if !privateRegular(filepath.Join(dir, name)) {
				return errors.New("private signing material is missing or not mode 0600")
			}
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	stage, err := os.MkdirTemp(root, ".record-key-")
	if err != nil {
		return err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return err
	}
	password := hex.EncodeToString(secret[:])
	if err := runCosign(bin, []string{"--bind", stage, "/stage", "--chdir", "/stage"}, password, "generate-key-pair"); err != nil {
		return errors.New("offline cosign key generation failed")
	}
	if err := os.Chmod(filepath.Join(stage, "cosign.pub"), 0o600); err != nil {
		return err
	}
	if !privateRegular(filepath.Join(stage, "cosign.key")) {
		return errors.New("generated key is not mode 0600")
	}
	if err := os.WriteFile(filepath.Join(stage, "password"), []byte(password), 0o600); err != nil {
		return err
	}
	if _, err := publicKey(stage); err != nil {
		return err
	}
	if err := os.Rename(stage, dir); err != nil {
		return err
	}
	return syncDir(root)
}

func privateRegular(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0o600
}

func loadSigner(root string) (signer, error) {
	dir := filepath.Join(root, keyName)
	fpr, err := publicKey(dir)
	if err != nil {
		return signer{}, err
	}
	bin, err := cosignBinary()
	if err != nil {
		return signer{}, err
	}
	return signer{binary: bin, dir: dir, fingerprint: fpr}, nil
}

func (s signer) sign(stage string) error {
	passwordPath, key := filepath.Join(s.dir, "password"), filepath.Join(s.dir, "cosign.key")
	if !privateRegular(passwordPath) || !privateRegular(key) {
		return errors.New("private signing material is missing or not mode 0600")
	}
	password, err := os.ReadFile(passwordPath)
	if err != nil {
		return errors.New("unable to read protected signing material")
	}
	mounts := []string{"--bind", stage, "/stage", "--ro-bind", key, "/signing.key", "--chdir", "/stage"}
	if err := runCosign(s.binary, mounts, string(password), "sign-blob", "--key", "/signing.key",
		"--signing-config", "/signing.json", "--trusted-root", "/trusted.json", "--bundle", signature, sealFile); err != nil {
		return errors.New("offline cosign blob signing failed")
	}
	return nil
}

func (s signer) verify(stage string) error {
	mounts := []string{"--ro-bind", filepath.Join(s.dir, "cosign.pub"), "/trust.pub",
		"--ro-bind", filepath.Join(stage, sealFile), "/seal.json",
		"--ro-bind", filepath.Join(stage, signature), "/seal.sigstore.json"}
	return runCosign(s.binary, mounts, "", "verify-blob", "--key", "/trust.pub",
		"--insecure-ignore-tlog", "--insecure-ignore-sct", "--trusted-root", "/trusted.json",
		"--bundle", "/seal.sigstore.json", "/seal.json")
}

func configFD(value string) (*os.File, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	_, err = w.WriteString(value)
	if err = errors.Join(err, w.Close()); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

// No cosign operation with private material or an untrusted bundle has
// network access. Mount only the bytes needed by that operation.
func runCosign(bin string, mounts []string, password string, args ...string) error {
	config, err := configFD(signingConfig)
	if err != nil {
		return err
	}
	defer config.Close()
	trust, err := configFD(trustedRoot)
	if err != nil {
		return err
	}
	defer trust.Close()
	bwrap := []string{"--unshare-net", "--die-with-parent", "--ro-bind", bin, "/cosign", "--tmpfs", "/tmp",
		"--ro-bind-data", "3", "/signing.json", "--ro-bind-data", "4", "/trusted.json"}
	bwrap = append(bwrap, mounts...)
	bwrap = append(append(bwrap, "--", "/cosign"), args...)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bwrap", bwrap...)
	cmd.ExtraFiles = []*os.File{config, trust}
	cmd.Env = []string{"HOME=/tmp", "SIGSTORE_NO_CACHE=true"}
	if password != "" {
		cmd.Env = append(cmd.Env, "COSIGN_PASSWORD="+password)
	}
	return cmd.Run()
}
