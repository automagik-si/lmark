package gate

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type packageLock struct {
	Path     string                   `json:"path,omitempty"`
	Format   string                   `json:"format"`
	SHA256   string                   `json:"sha256,omitempty"`
	Packages map[string]lockedPackage `json:"-"`
}

type unsupportedLockError struct {
	filename string
}

func (e *unsupportedLockError) Error() string {
	return "v1 verifies npm lockfile v2/v3 only (found " + e.filename + ")"
}

type dependencies struct {
	Dependencies map[string]string `json:"dependencies"`
	Development  map[string]string `json:"devDependencies"`
	Optional     map[string]string `json:"optionalDependencies"`
	Peer         map[string]string `json:"peerDependencies"`
	PeerMetadata map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta"`
	Workspaces json.RawMessage `json:"workspaces"`
}

func (d dependencies) empty() bool {
	return len(d.Dependencies)+len(d.Development)+len(d.Optional)+len(d.Peer)+len(d.Workspaces) == 0
}

type installedIdentity struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type lockedPackage struct {
	dependencies
	Name      string `json:"name"`
	Version   string `json:"version"`
	Resolved  string `json:"resolved"`
	Integrity string `json:"integrity"`
	Link      bool   `json:"link"`
	Optional  bool   `json:"optional"`
	InBundle  bool   `json:"inBundle"`
}

func readRegular(root *os.Root, name string, max int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > max {
		return nil, errors.New("expected a bounded regular file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max+1))
}

func readPackageLock(work string) (packageLock, error) {
	root, err := os.OpenRoot(work)
	if err != nil {
		return packageLock{}, err
	}
	defer root.Close()
	var manifest dependencies
	data, err := readRegular(root, "package.json", 4<<20)
	if err == nil {
		if err := json.Unmarshal(data, &manifest); err != nil {
			return packageLock{}, errors.New("invalid package.json")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return packageLock{}, err
	}
	for _, name := range []string{"npm-shrinkwrap.json", "package-lock.json"} {
		data, err := readRegular(root, name, 32<<20)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return packageLock{}, err
		}
		var lock struct {
			Version  int                      `json:"lockfileVersion"`
			Packages map[string]lockedPackage `json:"packages"`
		}
		if err := json.Unmarshal(data, &lock); err != nil || (lock.Version != 2 && lock.Version != 3) || len(lock.Packages) == 0 {
			return packageLock{}, errors.New("expected a resolved npm lockfile version 2 or 3")
		}
		top, ok := lock.Packages[""]
		if !ok || !sameDeps(top.dependencies, manifest) {
			return packageLock{}, errors.New("lockfile root does not match package.json")
		}
		sum := sha256.Sum256(data)
		return packageLock{Path: name, Format: fmt.Sprintf("npm/%d", lock.Version), SHA256: hex.EncodeToString(sum[:]), Packages: lock.Packages}, nil
	}
	for _, name := range []string{"yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"} {
		if _, err := root.Lstat(name); err == nil {
			return packageLock{}, &unsupportedLockError{filename: name}
		} else if !errors.Is(err, os.ErrNotExist) {
			return packageLock{}, err
		}
	}
	if !manifest.empty() {
		return packageLock{}, errors.New("declared dependencies require a lockfile")
	}
	return packageLock{Format: "empty"}, nil
}

func sameDeps(a, b dependencies) bool {
	// An omitted and an explicitly empty dependency map have the same meaning.
	equal := func(m, n map[string]string) bool { return len(m) == 0 && len(n) == 0 || reflect.DeepEqual(m, n) }
	return equal(a.Dependencies, b.Dependencies) && equal(a.Development, b.Development) &&
		equal(a.Optional, b.Optional) && equal(a.Peer, b.Peer) &&
		(len(a.PeerMetadata)+len(b.PeerMetadata) == 0 || reflect.DeepEqual(a.PeerMetadata, b.PeerMetadata))
}

func packagePath(path string) bool {
	return path != "." && fs.ValidPath(path) && !strings.ContainsAny(path, "\\:\x00")
}

func installedPackage(path string) bool {
	return strings.HasPrefix(path, "node_modules/") || strings.Contains(path, "/node_modules/")
}

func (l packageLock) sources() error {
	for path, p := range l.Packages {
		if path != "" && !packagePath(path) {
			return errors.New("invalid lockfile package path")
		}
		if !installedPackage(path) {
			if p.Link || p.Resolved != "" {
				return errors.New("invalid local workspace package")
			}
			continue
		}
		if p.Link {
			target := strings.TrimPrefix(p.Resolved, "file:")
			if !packagePath(target) || installedPackage(target) {
				return errors.New("dependency link leaves the workspace")
			}
			if _, ok := l.Packages[target]; !ok {
				return errors.New("dependency link target is absent from the lock")
			}
			continue
		}
		if p.InBundle && p.Resolved == "" && bundledBy(l.Packages, path) && p.Version != "" {
			continue
		}
		if strings.HasPrefix(p.Resolved, "file:") {
			target := strings.TrimPrefix(p.Resolved, "file:")
			if packagePath(target) && !installedPackage(target) && p.Version != "" {
				continue
			}
		}
		u, err := url.Parse(p.Resolved)
		if err != nil || !registryURL(u) || !canonicalRegistryPath(u) || !strings.Contains(u.Path, "/-/") ||
			p.Version == "" || !validIntegrity(p.Integrity) {
			return errors.New("each external package must resolve to an npm registry tarball with integrity")
		}
	}
	return nil
}

func bundledBy(packs map[string]lockedPackage, path string) bool {
	parent, _, found := strings.Cut(path, "/node_modules/")
	if !found {
		return false
	}
	owner, ok := packs[parent]
	return ok && installedPackage(parent) && owner.Resolved != ""
}

func validIntegrity(s string) bool {
	return len(strongestIntegrity(s)) != 0
}

func strongestIntegrity(s string) []string {
	var best []string
	var strongest int
	length := map[string]int{"sha1": 20, "sha256": 32, "sha384": 48, "sha512": 64}
	for _, token := range strings.Fields(s) {
		alg, encoded, _ := strings.Cut(token, "-")
		size := length[alg]
		if size == 0 || size < strongest {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(raw) != size {
			continue
		}
		if size > strongest {
			best = best[:0]
			strongest = size
		}
		best = append(best, token)
	}
	return best
}

func matchedIntegrity(integrity string, fetched map[string]bool) bool {
	for _, sri := range strongestIntegrity(integrity) {
		if fetched[sri] {
			return true
		}
	}
	return false
}

// dependencyTrees finds installer output roots without descending through a
// package. Their contents are separately checked against the full locked graph.
func dependencyTrees(work string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(work, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != work && d.Name() == "node_modules" {
			paths = append(paths, path)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	return paths, err
}

func stripDependencies(work, holding string) error {
	paths, err := dependencyTrees(work)
	if err != nil {
		return err
	}
	if err := os.Mkdir(holding, 0o700); err != nil {
		return err
	}
	for i, path := range paths {
		if err := os.Rename(path, filepath.Join(holding, fmt.Sprint(i))); err != nil {
			return err
		}
	}
	return nil
}

func (l packageLock) verify(work string, fetched map[string]map[string]bool) ([]installedIdentity, error) {
	root, err := os.OpenRoot(work)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	seen := map[string]bool{}
	graph := []installedIdentity{}
	var checkTree func(string) error
	checkTree = func(base string) error {
		info, err := root.Lstat(base)
		if err != nil || !info.IsDir() {
			return errors.New("node_modules must be a real directory")
		}
		entries, err := fs.ReadDir(root.FS(), base)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == ".bin" || name == ".package-lock.json" {
				continue
			}
			path := filepath.ToSlash(filepath.Join(base, name))
			if strings.HasPrefix(name, "@") {
				if err := checkTree(path); err != nil {
					return err
				}
				continue
			}
			p, ok := l.Packages[path]
			if !ok {
				return errors.New("installed package is absent from the lockfile")
			}
			if p.Link {
				target, err := root.Readlink(path)
				if err != nil || filepath.IsAbs(target) ||
					filepath.Clean(filepath.Join(filepath.Dir(path), target)) != strings.TrimPrefix(p.Resolved, "file:") {
					return errors.New("installed workspace link differs from the lock")
				}
			} else if !entry.IsDir() {
				return errors.New("installed package is not a regular directory")
			}
			data, err := readRegular(root, path+"/package.json", 4<<20)
			var actual lockedPackage
			expected := p.Name
			if expected == "" && !p.Link {
				_, expected, _ = strings.Cut("/"+path, "/node_modules/")
				if i := strings.LastIndex(expected, "/node_modules/"); i >= 0 {
					expected = expected[i+len("/node_modules/"):]
				}
			}
			if err != nil || json.Unmarshal(data, &actual) != nil || p.Version != "" && actual.Version != p.Version ||
				expected != "" && actual.Name != expected {
				return errors.New("installed package identity differs from the lock")
			}
			if strings.HasPrefix(p.Resolved, "https://") {
				uri, _ := url.Parse(p.Resolved)
				if !matchedIntegrity(p.Integrity, fetched[uri.Path]) {
					return errors.New("installed registry package has no matching tarball fetch and integrity")
				}
			}
			seen[path] = true
			graph = append(graph, installedIdentity{Path: path, Name: actual.Name})
			if !p.Link {
				nested := path + "/node_modules"
				if _, err := root.Lstat(nested); !errors.Is(err, os.ErrNotExist) {
					if err := checkTree(nested); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	trees, err := dependencyTrees(work)
	if err != nil {
		return nil, err
	}
	for _, path := range trees {
		rel, _ := filepath.Rel(work, path)
		if err := checkTree(filepath.ToSlash(rel)); err != nil {
			return nil, err
		}
	}
	for path, p := range l.Packages {
		if installedPackage(path) && !seen[path] && !p.Optional {
			return nil, errors.New("required locked package is absent after install")
		}
		if p.Link || installedPackage(path) && !seen[path] {
			continue
		}
		if err := checkEdges(seen, path, p.dependencies); err != nil {
			return nil, err
		}
	}
	return graph, nil
}

func checkEdges(installed map[string]bool, importer string, d dependencies) error {
	for i, group := range []map[string]string{d.Dependencies, d.Development, d.Peer} {
		for name := range group {
			if _, optional := d.Optional[name]; optional || i == 2 && d.PeerMetadata[name].Optional {
				continue
			}
			if !registryPath("/" + name) {
				return errors.New("invalid dependency name in the locked graph")
			}
			if kind, _, version := packageParts("/" + name); kind != "metadata" || version != nil {
				return errors.New("invalid dependency name in the locked graph")
			}
			base := importer
			for {
				if installed[filepath.ToSlash(filepath.Join(base, "node_modules", name))] {
					break
				}
				if base == "." || base == "" {
					return errors.New("required dependency edge does not resolve in the installed lock graph")
				}
				base = filepath.Dir(base)
			}
		}
	}
	return nil
}
