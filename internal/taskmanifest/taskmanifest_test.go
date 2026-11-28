package taskmanifest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTreeHashIsOrderAndContentSensitive(t *testing.T) {
	d := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(d, "b"), 0o755))
	must(os.WriteFile(filepath.Join(d, "a.txt"), []byte("a"), 0o644))
	must(os.WriteFile(filepath.Join(d, "b/c.txt"), []byte("c"), 0o644))
	must(os.Symlink("a.txt", filepath.Join(d, "link")))
	l, err := Listing(d)
	must(err)
	if len(l) != 3 || l[0].Path != "a.txt" || l[1].Path != "b/c.txt" || l[2].Path != "link" {
		t.Fatalf("listing %+v", l)
	}
	h1 := TreeSHA256(l)
	must(os.WriteFile(filepath.Join(d, "b/c.txt"), []byte("C"), 0o644))
	l2, _ := Listing(d)
	if TreeSHA256(l2) == h1 {
		t.Error("content change did not change the tree hash")
	}
}
