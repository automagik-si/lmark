package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"automagik.si/lmark/internal/runstore"
)

const DefaultKWhRateUSD = 0.15

// TelemetryOpts configures optional cost, token, and power measurement for a run.
type TelemetryOpts struct {
	Harness         string
	Profile         string
	Model           string
	WorkDir         string
	IsLocalOverride bool
	ManualCostUSD   float64
	PowerCmd        string
	ManualWatts     float64
	KWhRateUSD      float64
	VLLMMetricsURL  string
}

// EnergyMonitor samples GPU/SoC power draw in the background during an agent run
// and integrates total electrical energy (Wh).
type EnergyMonitor struct {
	mu       sync.Mutex
	source   string
	powerCmd string
	kwhRate  float64
	manualW  float64

	startTime  time.Time
	lastSample time.Time
	energyWh   float64
	wattSum    float64
	peakWatts  float64
	samples    int

	raplPath    string
	raplStartUJ uint64
	raplMaxUJ   uint64

	stopCh chan struct{}
	doneCh chan struct{}
}

// StartEnergyMonitor begins background power sampling if local energy tracking is active
// (explicit power-cmd/watts, or running a local model with local nvidia-smi / RAPL / hwmon).
func StartEnergyMonitor(opts TelemetryOpts, isLocal bool) *EnergyMonitor {
	kwh := opts.KWhRateUSD
	if kwh <= 0 {
		if v := strings.TrimSpace(os.Getenv("REALISM_BENCH_KWH_RATE")); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
				kwh = f
			}
		}
	}
	if kwh <= 0 {
		kwh = DefaultKWhRateUSD
	}

	powerCmd := strings.TrimSpace(opts.PowerCmd)
	if powerCmd == "" {
		powerCmd = strings.TrimSpace(os.Getenv("REALISM_BENCH_POWER_CMD"))
	}

	m := &EnergyMonitor{
		powerCmd:  powerCmd,
		kwhRate:   kwh,
		manualW:   opts.ManualWatts,
		startTime: time.Now(),
	}

	if powerCmd != "" {
		m.source = "power-cmd"
	} else if opts.ManualWatts > 0 {
		m.source = "manual"
		return m
	} else if !isLocal {
		// Only auto-sample host GPU/CPU energy when running a local model (or when explicitly asked).
		return nil
	} else if hasLocalNvidiaPower() {
		m.source = "nvidia-smi"
	} else if p, startUJ, maxUJ, ok := readLinuxRAPL(); ok {
		m.source = "rapl"
		m.raplPath = p
		m.raplStartUJ = startUJ
		m.raplMaxUJ = maxUJ
		return m
	} else if _, ok := readLinuxHwmonWatts(); ok {
		m.source = "hwmon"
	} else {
		return nil
	}

	m.stopCh = make(chan struct{})
	m.doneCh = make(chan struct{})
	m.lastSample = m.startTime

	// Take initial reading synchronously
	if w, ok := m.sampleWatts(); ok {
		m.recordSample(w, time.Now())
	}

	interval := 750 * time.Millisecond
	if m.source == "power-cmd" {
		interval = 1500 * time.Millisecond
	}

	go func() {
		defer close(m.doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-m.stopCh:
				if w, ok := m.sampleWatts(); ok {
					m.recordSample(w, time.Now())
				}
				return
			case now := <-ticker.C:
				if w, ok := m.sampleWatts(); ok {
					m.recordSample(w, now)
				}
			}
		}
	}()
	return m
}

// Stop halts background sampling and returns the integrated EnergyInfo (or nil if no valid reading).
func (m *EnergyMonitor) Stop(wallS float64) *runstore.EnergyInfo {
	if m == nil {
		return nil
	}
	if m.stopCh != nil {
		close(m.stopCh)
		<-m.doneCh
	}
	if wallS <= 0 {
		wallS = time.Since(m.startTime).Seconds()
	}

	switch m.source {
	case "manual":
		if m.manualW <= 0 || wallS <= 0 {
			return nil
		}
		wh := (m.manualW * wallS) / 3600.0
		return &runstore.EnergyInfo{
			EnergyWh:       round3(wh),
			AvgWatts:       round1(m.manualW),
			PeakWatts:      round1(m.manualW),
			Samples:        1,
			KWhRateUSD:     m.kwhRate,
			ElectricityUSD: round5((wh / 1000.0) * m.kwhRate),
			Source:         "manual",
		}

	case "rapl":
		if raw, err := os.ReadFile(m.raplPath); err == nil {
			if endUJ, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); err == nil {
				var diffUJ uint64
				if endUJ >= m.raplStartUJ {
					diffUJ = endUJ - m.raplStartUJ
				} else if m.raplMaxUJ > m.raplStartUJ {
					diffUJ = (m.raplMaxUJ - m.raplStartUJ) + endUJ
				}
				if diffUJ > 0 && wallS > 0 {
					joules := float64(diffUJ) / 1e6
					wh := joules / 3600.0
					avgW := joules / wallS
					return &runstore.EnergyInfo{
						EnergyWh:       round3(wh),
						AvgWatts:       round1(avgW),
						PeakWatts:      round1(avgW),
						Samples:        2,
						KWhRateUSD:     m.kwhRate,
						ElectricityUSD: round5((wh / 1000.0) * m.kwhRate),
						Source:         "rapl",
					}
				}
			}
		}
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.samples == 0 {
		return nil
	}
	avgW := m.wattSum / float64(m.samples)
	wh := m.energyWh
	if wh <= 0 && wallS > 0 && avgW > 0 {
		wh = (avgW * wallS) / 3600.0
	}
	return &runstore.EnergyInfo{
		EnergyWh:       round3(wh),
		AvgWatts:       round1(avgW),
		PeakWatts:      round1(m.peakWatts),
		Samples:        m.samples,
		KWhRateUSD:     m.kwhRate,
		ElectricityUSD: round5((wh / 1000.0) * m.kwhRate),
		Source:         m.source,
	}
}

func (m *EnergyMonitor) recordSample(w float64, now time.Time) {
	if w <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	dt := now.Sub(m.lastSample).Seconds()
	if dt > 0 && m.samples > 0 {
		m.energyWh += (w * dt) / 3600.0
	}
	m.lastSample = now
	m.wattSum += w
	m.samples++
	if w > m.peakWatts {
		m.peakWatts = w
	}
}

func (m *EnergyMonitor) sampleWatts() (float64, bool) {
	switch m.source {
	case "power-cmd":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "sh", "-c", m.powerCmd).Output()
		if err != nil {
			return 0, false
		}
		return parseWattsSum(string(out))
	case "nvidia-smi":
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=power.draw", "--format=csv,noheader,nounits").Output()
		if err != nil {
			return 0, false
		}
		return parseWattsSum(string(out))
	case "hwmon":
		return readLinuxHwmonWatts()
	}
	return 0, false
}

// parseWattsSum extracts and sums numeric watt readings from newline/comma-separated text.
func parseWattsSum(raw string) (float64, bool) {
	var sum float64
	found := false
	for _, field := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t'
	}) {
		clean := strings.TrimSuffix(strings.TrimSpace(field), "W")
		clean = strings.TrimSuffix(clean, "w")
		v, err := strconv.ParseFloat(clean, 64)
		if err == nil && v > 0 && v < 10000 {
			sum += v
			found = true
		}
	}
	return sum, found
}

func hasLocalNvidiaPower() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=power.draw", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return false
	}
	_, ok := parseWattsSum(string(out))
	return ok
}

func readLinuxRAPL() (path string, uj uint64, maxUJ uint64, ok bool) {
	if runtime.GOOS != "linux" {
		return "", 0, 0, false
	}
	candidates := []string{
		"/sys/class/powercap/intel-rapl:0/energy_uj",
		"/sys/class/powercap/amd-rapl:0/energy_uj",
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
		if err != nil {
			continue
		}
		maxPath := filepath.Join(filepath.Dir(p), "max_energy_range_uj")
		var maxV uint64
		if mraw, err := os.ReadFile(maxPath); err == nil {
			maxV, _ = strconv.ParseUint(strings.TrimSpace(string(mraw)), 10, 64)
		}
		return p, v, maxV, true
	}
	return "", 0, 0, false
}

func readLinuxHwmonWatts() (float64, bool) {
	if runtime.GOOS != "linux" {
		return 0, false
	}
	matches, _ := filepath.Glob("/sys/class/hwmon/hwmon*/power1_average")
	if len(matches) == 0 {
		matches, _ = filepath.Glob("/sys/class/hwmon/hwmon*/power1_input")
	}
	var sum float64
	found := false
	for _, p := range matches {
		nameRaw, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "name"))
		name := strings.ToLower(strings.TrimSpace(string(nameRaw)))
		if !strings.Contains(name, "amdgpu") && !strings.Contains(name, "nouveau") && !strings.Contains(name, "k10temp") && !strings.Contains(name, "coretemp") && !strings.Contains(name, "zenpower") {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		uw, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
		if err == nil && uw > 0 {
			sum += uw / 1e6 // microwatts -> watts
			found = true
		}
	}
	return sum, found
}

// DetectLocalEndpoint checks whether the harness/profile/model points to a local inference endpoint
// and returns (isLocal, optional vLLM /metrics URL).
func DetectLocalEndpoint(opts TelemetryOpts) (bool, string) {
	metricsURL := strings.TrimSpace(opts.VLLMMetricsURL)
	if metricsURL == "" {
		metricsURL = strings.TrimSpace(os.Getenv("REALISM_BENCH_VLLM_METRICS"))
	}
	if opts.IsLocalOverride || opts.PowerCmd != "" || opts.ManualWatts > 0 || metricsURL != "" {
		return true, metricsURL
	}

	h := strings.ToLower(strings.TrimSpace(opts.Harness))
	m := strings.ToLower(strings.TrimSpace(opts.Model))
	if strings.HasPrefix(m, "local/") || strings.HasPrefix(m, "ollama/") || strings.HasPrefix(m, "vllm/") || strings.HasPrefix(m, "mlx/") || strings.HasPrefix(m, "lmstudio/") {
		// Also try to discover omp baseUrl if omp profile is set
		if h == "omp" && opts.Profile != "" {
			if baseURL, ok := findOmpProfileBaseURL(opts.Profile); ok && isLocalBaseURL(baseURL) {
				return true, deriveMetricsURL(baseURL)
			}
		}
		return true, ""
	}
	if h == "omp" && opts.Profile != "" {
		if baseURL, ok := findOmpProfileBaseURL(opts.Profile); ok && isLocalBaseURL(baseURL) {
			return true, deriveMetricsURL(baseURL)
		}
	}
	return false, ""
}

func findOmpProfileBaseURL(profile string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	p := filepath.Join(home, ".omp", "profiles", profile, "agent", "models.yml")
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "baseUrl:") {
			v := strings.TrimSpace(strings.TrimPrefix(trim, "baseUrl:"))
			v = strings.Trim(v, `"'`)
			if v != "" {
				return v, true
			}
		}
	}
	return "", false
}

func isLocalBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1" ||
		strings.HasPrefix(host, "10.") || strings.HasPrefix(host, "192.168.") ||
		strings.HasPrefix(host, "100.") || strings.HasSuffix(host, ".local")
}

func deriveMetricsURL(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	trimmed = strings.TrimSuffix(trimmed, "/v1")
	return trimmed + "/metrics"
}

type vllmSnapshot struct {
	promptTokens float64
	genTokens    float64
	ok           bool
}

func scrapeVLLMMetrics(metricsURL string) vllmSnapshot {
	if metricsURL == "" {
		return vllmSnapshot{}
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(metricsURL)
	if err != nil {
		return vllmSnapshot{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return vllmSnapshot{}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return vllmSnapshot{}
	}
	var snap vllmSnapshot
	for _, line := range strings.Split(string(body), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		metric := fields[0]
		val, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		if err != nil {
			continue
		}
		if strings.HasPrefix(metric, "vllm:prompt_tokens_total") {
			snap.promptTokens += val
			snap.ok = true
		} else if strings.HasPrefix(metric, "vllm:generation_tokens_total") {
			snap.genTokens += val
			snap.ok = true
		}
	}
	return snap
}

// CollectUsage extracts token and cost telemetry after the harness finishes.
// Returns nil only if zero usage, cost, or local signal could be determined.
func CollectUsage(opts TelemetryOpts, startedAt, endedAt time.Time, isLocal bool, vllmBefore, vllmAfter vllmSnapshot, energy *runstore.EnergyInfo) *runstore.UsageInfo {
	var u *runstore.UsageInfo
	switch strings.ToLower(strings.TrimSpace(opts.Harness)) {
	case "omp":
		u = parseOmpSessionUsage(opts.Profile, opts.WorkDir, startedAt, endedAt)
	case "claude":
		u = parseClaudeSessionUsage(opts.WorkDir, startedAt, endedAt)
	case "codex":
		u = parseCodexSessionUsage(opts.WorkDir, startedAt, endedAt)
	}
	if u == nil {
		u = &runstore.UsageInfo{}
	}
	if isLocal {
		u.IsLocal = true
	}

	// Fallback / supplement local tokens from vLLM Prometheus /metrics delta
	if u.InputTokens == 0 && u.OutputTokens == 0 && vllmBefore.ok && vllmAfter.ok {
		dp := int64(math.Round(vllmAfter.promptTokens - vllmBefore.promptTokens))
		dg := int64(math.Round(vllmAfter.genTokens - vllmBefore.genTokens))
		if dp > 0 || dg > 0 {
			if dp > 0 {
				u.InputTokens = dp
			}
			if dg > 0 {
				u.OutputTokens = dg
			}
			u.TotalTokens = u.InputTokens + u.OutputTokens
		}
	}
	if u.TotalTokens == 0 && (u.InputTokens > 0 || u.OutputTokens > 0 || u.CachedInputTokens > 0) {
		u.TotalTokens = u.InputTokens + u.CachedInputTokens + u.OutputTokens
	}

	if opts.ManualCostUSD > 0 {
		u.CostUSD = round5(opts.ManualCostUSD)
		u.CostSource = "manual"
	} else if u.CostUSD > 0 {
		u.CostUSD = round5(u.CostUSD)
		if u.CostSource == "" {
			u.CostSource = "harness"
		}
	} else if u.IsLocal {
		if energy != nil && energy.ElectricityUSD > 0 {
			u.CostUSD = round5(energy.ElectricityUSD)
			u.CostSource = "electricity"
		}
	} else if u.InputTokens > 0 || u.OutputTokens > 0 {
		if est, ok := EstimateCloudCostUSD(opts.Model, u.InputTokens, u.CachedInputTokens, u.OutputTokens); ok {
			u.CostUSD = round5(est)
			u.CostSource = "pricing_table"
		}
	}

	if !u.IsLocal && u.TotalTokens == 0 && u.CostUSD == 0 {
		return nil
	}
	return u
}

// parseOmpSessionUsage reads omp session JSONL files created/modified during the run for workDir.
func parseOmpSessionUsage(profile, workDir string, startedAt, endedAt time.Time) *runstore.UsageInfo {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	base := filepath.Join(home, ".omp", "agent", "sessions")
	if strings.TrimSpace(profile) != "" {
		base = filepath.Join(home, ".omp", "profiles", profile, "agent", "sessions")
	}
	encoded := encodeSessionDir(workDir)
	candidates, _ := filepath.Glob(filepath.Join(base, "*"+encoded+"*", "*.jsonl"))
	if len(candidates) == 0 {
		candidates, _ = filepath.Glob(filepath.Join(base, "*", "*.jsonl"))
	}

	winStart := startedAt.Add(-5 * time.Second)
	winEnd := endedAt.Add(15 * time.Second)

	var out runstore.UsageInfo
	var matched bool
	for _, fp := range candidates {
		st, err := os.Stat(fp)
		if err != nil || st.ModTime().Before(winStart) || st.ModTime().After(winEnd) {
			continue
		}
		if len(candidates) > 1 && !strings.Contains(fp, encoded) {
			// Ensure we only read sessions matching this workspace if falling back to wildcard
			continue
		}
		f, err := os.Open(fp)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var rec struct {
				Type    string `json:"type"`
				Message struct {
					Usage struct {
						Input      int64 `json:"input"`
						Output     int64 `json:"output"`
						CacheRead  int64 `json:"cacheRead"`
						CacheWrite int64 `json:"cacheWrite"`
						Cost       struct {
							Total float64 `json:"total"`
						} `json:"cost"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(sc.Bytes(), &rec) != nil {
				continue
			}
			if rec.Type != "message" {
				continue
			}
			u := rec.Message.Usage
			if u.Input == 0 && u.Output == 0 && u.CacheRead == 0 && u.Cost.Total == 0 {
				continue
			}
			matched = true
			out.InputTokens += u.Input + u.CacheWrite
			out.CachedInputTokens += u.CacheRead
			out.OutputTokens += u.Output
			out.CostUSD += u.Cost.Total
		}
		_ = f.Close()
	}
	if !matched {
		return nil
	}
	out.TotalTokens = out.InputTokens + out.CachedInputTokens + out.OutputTokens
	if out.CostUSD > 0 {
		out.CostSource = "harness"
	}
	return &out
}

// parseClaudeSessionUsage reads Claude Code JSONL logs for workDir, deduplicating streaming chunks by message.id.
func parseClaudeSessionUsage(workDir string, startedAt, endedAt time.Time) *runstore.UsageInfo {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	encoded := encodeClaudeDir(workDir)
	projDir := filepath.Join(home, ".claude", "projects", encoded)
	candidates, _ := filepath.Glob(filepath.Join(projDir, "*.jsonl"))
	if len(candidates) == 0 {
		candidates, _ = filepath.Glob(filepath.Join(home, ".claude", "projects", "*"+filepath.Base(workDir)+"*", "*.jsonl"))
	}

	winStart := startedAt.Add(-5 * time.Second)
	winEnd := endedAt.Add(15 * time.Second)

	type msgUsage struct {
		in, cacheRead, cacheCreate, out int64
		cost                            float64
	}
	byMsg := map[string]msgUsage{}
	var anonCost float64
	matched := false

	for _, fp := range candidates {
		st, err := os.Stat(fp)
		if err != nil || st.ModTime().Before(winStart) || st.ModTime().After(winEnd) {
			continue
		}
		f, err := os.Open(fp)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var rec struct {
				Type         string  `json:"type"`
				CWD          string  `json:"cwd"`
				CostUSD      float64 `json:"costUSD"`
				TotalCostUSD float64 `json:"total_cost_usd"`
				Message      struct {
					ID    string `json:"id"`
					Usage struct {
						InputTokens              int64 `json:"input_tokens"`
						CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
						CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
						OutputTokens             int64 `json:"output_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(sc.Bytes(), &rec) != nil {
				continue
			}
			if rec.CWD != "" && filepath.Clean(rec.CWD) != filepath.Clean(workDir) {
				continue
			}
			if rec.TotalCostUSD > anonCost {
				anonCost = rec.TotalCostUSD
				matched = true
			}
			u := rec.Message.Usage
			if rec.Type == "assistant" && (u.InputTokens > 0 || u.OutputTokens > 0 || u.CacheReadInputTokens > 0 || u.CacheCreationInputTokens > 0) {
				matched = true
				key := rec.Message.ID
				if key == "" {
					key = strconv.Itoa(len(byMsg))
				}
				cur := byMsg[key]
				if u.OutputTokens >= cur.out {
					cur.in = u.InputTokens
					cur.cacheCreate = u.CacheCreationInputTokens
					cur.cacheRead = u.CacheReadInputTokens
					cur.out = u.OutputTokens
				}
				if rec.CostUSD > cur.cost {
					cur.cost = rec.CostUSD
				}
				byMsg[key] = cur
			}
		}
		_ = f.Close()
	}
	if !matched {
		return nil
	}
	var out runstore.UsageInfo
	for _, mu := range byMsg {
		out.InputTokens += mu.in + mu.cacheCreate
		out.CachedInputTokens += mu.cacheRead
		out.OutputTokens += mu.out
		out.CostUSD += mu.cost
	}
	if anonCost > out.CostUSD {
		out.CostUSD = anonCost
	}
	out.TotalTokens = out.InputTokens + out.CachedInputTokens + out.OutputTokens
	if out.CostUSD > 0 {
		out.CostSource = "harness"
	}
	return &out
}

// parseCodexSessionUsage reads Codex rollout JSONL logs matching workDir and returns the final total_token_usage.
func parseCodexSessionUsage(workDir string, startedAt, endedAt time.Time) *runstore.UsageInfo {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dayDir := filepath.Join(home, ".codex", "sessions", startedAt.Format("2006"), startedAt.Format("01"), startedAt.Format("02"))
	candidates, _ := filepath.Glob(filepath.Join(dayDir, "*.jsonl"))
	if endedAt.Format("2006-01-02") != startedAt.Format("2006-01-02") {
		endDir := filepath.Join(home, ".codex", "sessions", endedAt.Format("2006"), endedAt.Format("01"), endedAt.Format("02"))
		more, _ := filepath.Glob(filepath.Join(endDir, "*.jsonl"))
		candidates = append(candidates, more...)
	}

	winStart := startedAt.Add(-5 * time.Second)
	winEnd := endedAt.Add(15 * time.Second)
	cleanWork := filepath.Clean(workDir)

	var best *runstore.UsageInfo
	for _, fp := range candidates {
		st, err := os.Stat(fp)
		if err != nil || st.ModTime().Before(winStart) || st.ModTime().After(winEnd) {
			continue
		}
		f, err := os.Open(fp)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		cwdMatch := false
		var last runstore.UsageInfo
		hasTok := false
		for sc.Scan() {
			line := sc.Bytes()
			var header struct {
				Type    string `json:"type"`
				Payload struct {
					Type string `json:"type"`
					CWD  string `json:"cwd"`
					Info *struct {
						TotalTokenUsage *struct {
							InputTokens           int64 `json:"input_tokens"`
							CachedInputTokens     int64 `json:"cached_input_tokens"`
							OutputTokens          int64 `json:"output_tokens"`
							ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
							TotalTokens           int64 `json:"total_tokens"`
						} `json:"total_token_usage"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &header) != nil {
				continue
			}
			if header.Type == "session_meta" {
				if filepath.Clean(header.Payload.CWD) == cleanWork {
					cwdMatch = true
				} else if header.Payload.CWD != "" {
					break
				}
			}
			if header.Type == "event_msg" && header.Payload.Type == "token_count" && header.Payload.Info != nil && header.Payload.Info.TotalTokenUsage != nil {
				tu := header.Payload.Info.TotalTokenUsage
				// Codex input_tokens includes cached_input_tokens; separate non-cached vs cached cleanly.
				nonCached := tu.InputTokens - tu.CachedInputTokens
				if nonCached < 0 {
					nonCached = tu.InputTokens
				}
				last = runstore.UsageInfo{
					InputTokens:       nonCached,
					CachedInputTokens: tu.CachedInputTokens,
					OutputTokens:      tu.OutputTokens,
					ReasoningTokens:   tu.ReasoningOutputTokens,
					TotalTokens:       tu.TotalTokens,
				}
				hasTok = true
			}
		}
		_ = f.Close()
		if cwdMatch && hasTok {
			cp := last
			best = &cp
		}
	}
	return best
}

func encodeSessionDir(workDir string) string {
	clean := filepath.Clean(workDir)
	clean = strings.TrimPrefix(clean, "/")
	return strings.ReplaceAll(clean, "/", "-")
}

func encodeClaudeDir(workDir string) string {
	clean := filepath.Clean(workDir)
	return strings.ReplaceAll(clean, "/", "-")
}

// EstimateCloudCostUSD computes an estimated API USD cost from token counts using public
// list prices ($ per 1M tokens) when a harness reports tokens without a direct dollar total.
func EstimateCloudCostUSD(model string, inputTok, cachedTok, outputTok int64) (float64, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	type rate struct{ in, cached, out float64 } // USD per 1M tokens
	var r rate
	matched := true
	switch {
	case strings.Contains(m, "opus"):
		r = rate{15.0, 1.5, 75.0}
	case strings.Contains(m, "sonnet"):
		r = rate{3.0, 0.30, 15.0}
	case strings.Contains(m, "haiku"):
		r = rate{0.80, 0.08, 4.0}
	case strings.Contains(m, "deepseek"):
		r = rate{0.27, 0.07, 1.10}
	case strings.Contains(m, "gemini") && strings.Contains(m, "flash"):
		r = rate{0.15, 0.0375, 0.60}
	case strings.Contains(m, "gemini"):
		r = rate{1.25, 0.3125, 10.0}
	case strings.Contains(m, "gpt-5") || strings.Contains(m, "gpt-6"):
		r = rate{2.0, 0.20, 8.0}
	case strings.Contains(m, "gpt-4o-mini") || strings.Contains(m, "o4-mini"):
		r = rate{0.60, 0.15, 2.40}
	case strings.Contains(m, "gpt-4o") || strings.Contains(m, "o3"):
		r = rate{2.50, 1.25, 10.0}
	case strings.Contains(m, "qwen"):
		r = rate{0.40, 0.10, 1.60}
	default:
		matched = false
	}
	if !matched {
		return 0, false
	}
	usd := (float64(inputTok)*r.in + float64(cachedTok)*r.cached + float64(outputTok)*r.out) / 1e6
	return usd, usd > 0
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func round5(v float64) float64 { return math.Round(v*100000) / 100000 }
