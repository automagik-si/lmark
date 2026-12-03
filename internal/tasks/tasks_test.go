package tasks

import (
	"os"
	"testing"
)

func TestBuiltinTasksFallback(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()
	t.Setenv("LMARK_TASKS_DIR", "")

	list, err := List()
	if err != nil {
		t.Fatalf("List() failed outside repo: %v", err)
	}
	if len(list) < 2 {
		t.Fatalf("expected at least 2 built-in tasks, got %d", len(list))
	}
	dusk, err := Load("dusk-regatta")
	if err != nil {
		t.Fatalf("Load(dusk-regatta) failed: %v", err)
	}
	if dusk.Prompt == "" || dusk.Title == "" {
		t.Fatalf("dusk-regatta missing prompt or title: %+v", dusk)
	}
}
