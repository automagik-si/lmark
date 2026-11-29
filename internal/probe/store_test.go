package probe

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifierRootRejectsWorktreeSymlink(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	repo := filepath.Join(base, "worktree")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: /tmp/worktree"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "alias")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	if store, err := OpenStore(filepath.Join(link, "verifier"), "", "", ""); err == nil {
		store.Close()
		t.Fatal("opened a verifier inside a linked Git worktree")
	}
}

func TestImmutableObjectsRejectReplacement(t *testing.T) {
	t.Parallel()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for range 2 {
		if err := Write(root, "objects/object", []byte("initial"), true); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(root, "objects/object", []byte("replacement"), true); err == nil {
		t.Fatal("replaced an immutable object")
	}
	value, err := root.ReadFile("objects/object")
	if err != nil || string(value) != "initial" {
		t.Fatalf("immutable object changed: %s, %v", value, err)
	}
}
