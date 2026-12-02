package harness

import (
	"slices"
	"testing"
)

func TestBuildCommandPresets(t *testing.T) {
	argv, err := BuildCommand(LaunchOpts{
		Harness: "agy",
		Model:   "neon",
		Effort:  "high",
		Yolo:    true,
		Prompt:  "Build Dusk Regatta",
	})
	if err != nil {
		t.Fatalf("agy BuildCommand: %v", err)
	}
	want := []string{"agy", "--model", "neon", "--effort", "high", "--dangerously-skip-permissions", "-i", "Build Dusk Regatta"}
	if !slices.Equal(argv, want) {
		t.Fatalf("got %v, want %v", argv, want)
	}

	argv, err = BuildCommand(LaunchOpts{
		Harness:    "custom",
		CustomCmd:  "my-cli --file {prompt_file}",
		PromptFile: "/tmp/PROMPT.md",
	})
	if err != nil {
		t.Fatalf("custom BuildCommand: %v", err)
	}
	if len(argv) != 3 || argv[0] != "sh" || argv[2] != "my-cli --file /tmp/PROMPT.md" {
		t.Fatalf("unexpected custom argv: %v", argv)
	}

	argv, err = BuildCommand(LaunchOpts{Harness: "manual"})
	if err != nil || argv != nil {
		t.Fatalf("manual should return nil argv, got %v, err=%v", argv, err)
	}
}
