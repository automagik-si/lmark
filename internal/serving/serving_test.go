package serving

import (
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
