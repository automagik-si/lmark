package runner

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseWattsSum(t *testing.T) {
	w, ok := parseWattsSum("86.42\n84.18\n")
	if !ok {
		t.Fatal("expected ok=true")
	}
	if math.Abs(w-170.60) > 0.01 {
		t.Fatalf("got %.2f, want 170.60", w)
	}
	w2, ok := parseWattsSum("120.5W, 95.5w")
	if !ok || math.Abs(w2-216.0) > 0.01 {
		t.Fatalf("got %.2f ok=%v, want 216.0", w2, ok)
	}
	if _, ok := parseWattsSum("N/A\n[Not Supported]"); ok {
		t.Fatal("expected ok=false for non-numeric output")
	}
}

func TestEnergyMonitorManualAndPowerCmd(t *testing.T) {
	m := StartEnergyMonitor(TelemetryOpts{ManualWatts: 180, KWhRateUSD: 0.20}, true)
	if m == nil {
		t.Fatal("expected monitor for manual watts")
	}
	e := m.Stop(1800) // 0.5 hours at 180W = 90 Wh = 0.09 kWh -> $0.018
	if e == nil {
		t.Fatal("expected EnergyInfo")
	}
	if math.Abs(e.EnergyWh-90.0) > 0.01 {
		t.Fatalf("EnergyWh = %.3f, want 90.0", e.EnergyWh)
	}
	if math.Abs(e.ElectricityUSD-0.018) > 0.0001 {
		t.Fatalf("ElectricityUSD = %.5f, want 0.018", e.ElectricityUSD)
	}

	m2 := StartEnergyMonitor(TelemetryOpts{PowerCmd: "printf '85.0\\n85.0\\n'", KWhRateUSD: 0.15}, true)
	if m2 == nil {
		t.Fatal("expected monitor for power-cmd")
	}
	time.Sleep(120 * time.Millisecond)
	e2 := m2.Stop(0)
	if e2 == nil || e2.Source != "power-cmd" || math.Abs(e2.AvgWatts-170.0) > 0.5 || e2.Samples < 2 {
		t.Fatalf("unexpected power-cmd result: %+v", e2)
	}
}

func TestVLLMMetricsDeltaAndLocalUsage(t *testing.T) {
	promptVal := 1000.0
	genVal := 200.0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "# HELP vllm:prompt_tokens_total\nvllm:prompt_tokens_total{model_name=\"qwen4\"} %.0f\nvllm:generation_tokens_total{model_name=\"qwen4\"} %.0f\n", promptVal, genVal)
	}))
	defer srv.Close()

	before := scrapeVLLMMetrics(srv.URL)
	if !before.ok || before.promptTokens != 1000 || before.genTokens != 200 {
		t.Fatalf("unexpected before snapshot: %+v", before)
	}
	promptVal = 15000
	genVal = 4200
	after := scrapeVLLMMetrics(srv.URL)

	energy := StartEnergyMonitor(TelemetryOpts{ManualWatts: 180, KWhRateUSD: 0.15}, true).Stop(600)
	usage := CollectUsage(TelemetryOpts{Harness: "omp", Model: "local/Qwen/Qwen4-35B-A3B"}, time.Now().Add(-10*time.Minute), time.Now(), true, before, after, energy)
	if usage == nil {
		t.Fatal("expected non-nil UsageInfo")
	}
	if !usage.IsLocal {
		t.Fatal("expected IsLocal=true")
	}
	if usage.InputTokens != 14000 || usage.OutputTokens != 4000 || usage.TotalTokens != 18000 {
		t.Fatalf("unexpected token deltas: %+v", usage)
	}
	if usage.CostSource != "electricity" || usage.CostUSD <= 0 {
		t.Fatalf("expected electricity cost, got %+v", usage)
	}
}

func TestIsLocalBaseURLAndDeriveMetrics(t *testing.T) {
	if !isLocalBaseURL("http://127.0.0.1:18000/v1") {
		t.Fatal("expected loopback to be local")
	}
	if isLocalBaseURL("https://api.openai.com/v1") {
		t.Fatal("expected api.openai.com to be remote")
	}
	if got := deriveMetricsURL("http://127.0.0.1:18000/v1/"); got != "http://127.0.0.1:18000/metrics" {
		t.Fatalf("deriveMetricsURL = %q", got)
	}
}
