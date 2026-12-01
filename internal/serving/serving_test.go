package serving

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRedactArgv(t *testing.T) {
	in := []string{"vllm", "serve", "/models/nvfp4", "--api-key", "s3cr3t", "--hf-token=abc", "--max-num-seqs", "4",
		"--kv-cache-memory-bytes", "123"}
	want := []string{"vllm", "serve", "/models/nvfp4", "--api-key", "<redacted by lmark>", "--hf-token=<redacted by lmark>",
		"--max-num-seqs", "4", "--kv-cache-memory-bytes", "123"}
	if got := RedactArgv(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestApplySentSamplingPopulatesWireValues(t *testing.T) {
	dir := t.TempDir()
	relayPath := filepath.Join(dir, "relay.jsonl")
	line := `{"ev":"req","method":"POST","path":"/v1/chat/completions","sent_sampling":{"max_tokens":65536,"reasoning_effort":"high"}}` + "\n"
	if err := os.WriteFile(relayPath, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	miss := &Missing{}
	block := Block(Facts{}, nil, miss)
	ApplySentSampling(block, relayPath, miss)
	sent := block["sampling"].(map[string]any)["sent"].(map[string]any)
	if sent["max_tokens"] != int64(65536) {
		t.Fatalf("sent.max_tokens = %v, want 65536", sent["max_tokens"])
	}
	if sent["temperature"] != nil {
		t.Fatalf("sent.temperature = %v, want nil", sent["temperature"])
	}
	for _, entry := range miss.Entries {
		if entry["field"] == "serving.sampling.sent.max_tokens" {
			t.Fatalf("unexpected missing entry for captured max_tokens: %v", entry)
		}
	}
}
