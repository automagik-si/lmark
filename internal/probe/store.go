package probe

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/jcs"
)

var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func IsDigest(value string) bool { return digestPattern.MatchString(value) }
func Digest(data []byte) string  { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

type Store struct {
	*os.Root
	Path string
}

func resolved(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for p := abs; ; p = filepath.Dir(p) {
		actual, err := filepath.EvalSymlinks(p)
		if err == nil {
			rel, err := filepath.Rel(p, abs)
			return filepath.Join(actual, rel), err
		}
		// A dangling symlink must never be treated as a future directory.
		if _, linkErr := os.Lstat(p); !errors.Is(linkErr, os.ErrNotExist) {
			return "", err
		}
		if !errors.Is(err, os.ErrNotExist) || p == filepath.Dir(p) {
			return "", err
		}
	}
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

func outsideGit(path string) bool {
	for p := path; ; p = filepath.Dir(p) {
		git := filepath.Join(p, ".git")
		marker, err := os.Lstat(git)
		switch {
		case err == nil && !marker.IsDir():
			return false
		case err == nil:
			if _, err := os.Lstat(filepath.Join(git, "HEAD")); !errors.Is(err, os.ErrNotExist) {
				return false
			}
		case !errors.Is(err, os.ErrNotExist):
			return false
		}
		if _, err := os.Lstat(filepath.Join(p, "HEAD")); err == nil {
			if info, err := os.Stat(filepath.Join(p, "objects")); err == nil && info.IsDir() {
				return false
			}
		}
		if p == filepath.Dir(p) {
			return true
		}
	}
}

func OpenStore(path, repo, runs, jails string, gateMounts ...string) (*Store, error) {
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, ".local/share/lmark/verifier")
	}
	path, err := resolved(path)
	if err != nil {
		return nil, err
	}
	if !outsideGit(path) {
		return nil, errors.New("verifier root must be outside Git repositories and worktrees")
	}
	forbidden := append([]string{repo, runs, jails, "/proc", "/dev"}, gateMounts...)
	j := jail.Jail{Root: filepath.Join(jails, "run"), Toolchain: jail.DefaultToolchain()}
	for _, m := range j.Mounts() {
		if m.Kind == "ro" || m.Kind == "rw" {
			forbidden = append(forbidden, m.Source)
		}
	}
	for _, dir := range forbidden {
		if dir == "" {
			continue
		}
		dir, err := resolved(dir)
		if err != nil {
			return nil, err
		}
		if within(path, dir) || within(dir, path) {
			return nil, errors.New("verifier root overlaps a repository, run store or jail mount")
		}
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm() != 0o700 {
		root.Close()
		return nil, errors.New("verifier root must have mode 0700")
	}
	return &Store{Root: root, Path: path}, nil
}

func encode(value any) ([]byte, error) { return jcs.Canonicalize(value) }

func (s *Store) Put(group string, value any) (string, error) {
	data, err := encode(value)
	if err != nil {
		return "", err
	}
	return s.PutBytes(group, data)
}

func objectPath(group, digest string) string {
	return filepath.Join(group, strings.TrimPrefix(digest, "sha256:"))
}

func (s *Store) PutBytes(group string, data []byte) (string, error) {
	digest := Digest(data)
	return digest, Write(s.Root, objectPath(group, digest), data, true)
}

func (s *Store) ReadObject(group, digest string, target any) error {
	if !IsDigest(digest) {
		return errors.New("invalid verifier digest")
	}
	data, err := s.ReadFile(objectPath(group, digest))
	if err != nil {
		return err
	}
	if Digest(data) != digest {
		return errors.New("verifier object failed its checksum")
	}
	return json.Unmarshal(data, target)
}

func (s *Store) Publish(path string, value any) error {
	data, err := encode(value)
	if err != nil {
		return err
	}
	return Write(s.Root, path, data, false)
}

func (s *Store) ReadJSON(path string, target any) error {
	data, err := s.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// Write stages a private file and publishes it atomically. Immutable objects
// use a hard link so concurrent writers cannot replace an existing revision.
func Write(root *os.Root, path string, data []byte, immutable bool) error {
	dir := filepath.Dir(path)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	temp := filepath.Join(dir, ".write-"+hex.EncodeToString(nonce[:]))
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if !immutable {
		return root.Rename(temp, path)
	}
	if err := root.Link(temp, path); !errors.Is(err, os.ErrExist) {
		return err
	}
	got, err := root.ReadFile(path)
	if err == nil && !bytes.Equal(got, data) {
		return errors.New("immutable verifier file differs from existing content")
	}
	return err
}
