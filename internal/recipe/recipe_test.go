package recipe

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleCatalog = `{
  "schema_version": "1.0",
  "recipes": [
    {
      "id": "qwen4-35b-a3b/rtx-4060-ti-16gb-x2/strata-swarm-6x131k-pipedmtp",
      "badge": "Strata v0.2.28 · UD-IQ4_XS · Q4_0 KV · 6×131K",
      "engine": "Strata",
      "engine_version": "v0.2.28",
      "weights_quant": "UD-IQ4_XS",
      "kv_quant": "q4_0",
      "context_window": 131072,
      "parallel_slots": 6,
      "spec_decode": "Native Q4_0 MTP",
      "hardware": {
        "gpus": "2× NVIDIA GeForce RTX 4060 Ti 16GB",
        "arch": "Ada SM89",
        "vram_gib_total": 32
      },
      "client_harness": {
        "harness": "omp",
        "effort": "high",
        "max_tokens": 49152
      },
      "recipe_card_url": "https://example.org/RECIPE-CARD.md",
      "agent_prompt": "Deploy Strata 6x131K"
    },
    {
      "id": "qwen4-35b-a3b/rtx-4060-ti-16gb-x2/sglang-swarm-vision-hicache-s16",
      "badge": "SGLang NVFP4 · Vision + HiCache · FP8 KV · 80K×16",
      "engine": "SGLang",
      "vision": true,
      "hardware": {
        "gpus": "2× NVIDIA GeForce RTX 4060 Ti 16GB",
        "vram_gib_total": 32
      }
    }
  ]
}`

func TestResolveFromCatalogURLAndSuffixAndFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sampleCatalog))
	}))
	defer srv.Close()

	t.Setenv("REALISM_BENCH_RECIPES_URL", srv.URL)

	// 1. Exact ID lookup via catalog URL
	r1, err := Resolve("qwen4-35b-a3b/rtx-4060-ti-16gb-x2/strata-swarm-6x131k-pipedmtp")
	if err != nil {
		t.Fatalf("Resolve exact ID: %v", err)
	}
	if r1.Engine != "Strata" || r1.ContextWindow != 131072 || r1.ParallelSlots != 6 {
		t.Fatalf("unexpected r1 fields: %+v", r1)
	}
	if r1.HardwareGPUs != "2× NVIDIA GeForce RTX 4060 Ti 16GB" || r1.HardwareVRAMGiB != 32 {
		t.Fatalf("hardware flattening failed: %+v", r1)
	}
	if !strings.Contains(r1.ClientHarness, "omp") || !strings.Contains(r1.ClientHarness, "effort=high") {
		t.Fatalf("client_harness flattening failed: %q", r1.ClientHarness)
	}

	// 2. Unique suffix ID lookup
	r2, err := Resolve("sglang-swarm-vision-hicache-s16")
	if err != nil {
		t.Fatalf("Resolve suffix ID: %v", err)
	}
	if r2.Engine != "SGLang" || !r2.Vision {
		t.Fatalf("unexpected r2: %+v", r2)
	}

	// 3. Local file#id lookup
	tmp := t.TempDir()
	catFile := filepath.Join(tmp, "recipes.json")
	if err := os.WriteFile(catFile, []byte(sampleCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	r3, err := Resolve(catFile + "#strata-swarm-6x131k-pipedmtp")
	if err != nil || r3.ID != r1.ID {
		t.Fatalf("local catalog#id failed: %+v, err=%v", r3, err)
	}

	// 4. Flat single recipe JSON file
	flatFile := filepath.Join(tmp, "single.json")
	if err := os.WriteFile(flatFile, []byte(`{"id":"custom/vllm","engine":"vLLM","weights_quant":"FP8","kv_quant":"fp8","hardware_gpus":"1x RTX 4090","client_harness":"claude"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r4, err := Resolve(flatFile)
	if err != nil || r4.ID != "custom/vllm" || r4.HardwareGPUs != "1x RTX 4090" || r4.ClientHarness != "claude" || r4.Badge == "" {
		t.Fatalf("single JSON failed: %+v, err=%v", r4, err)
	}
}
