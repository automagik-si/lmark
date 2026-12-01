// Package serving builds the serving block (RFC-0002 section 3) from the engine: GET /v1/models through the relay,
// and read-only commands in the inference container
// (`incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- sh -c <script>`): systemctl show, /proc/<pid>/cmdline,
// sha256sum, grep, nvidia-smi. Nothing here starts, stops or reconfigures anything.
package serving

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Defaults, overridable by environment (LMARK_INCUS_TARGET, LMARK_INCUS_PROJECT, LMARK_RELAY). Relay has no
// default: the runner sets it to the run's own lmark-relay, and the shared relay is never used for runs.
var (
	IncusTarget  = envOr("LMARK_INCUS_TARGET", "gpu-host-os:gpu-workbench")
	IncusProject = envOr("LMARK_INCUS_PROJECT", "arcak-svc")
	Relay        = os.Getenv("LMARK_RELAY")
	EngineUnit   = "serve-agent"
	EngineLog    = "/models/logs/serve-agent.log"
	Checkpoint   = "/models/nvfp4"
	PatchesMD    = "/models/engines/vllm/PATCHES.md"
	VenvGlob     = "/models/engines/vllm/.venv/lib/python3*/site-packages"
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// remoteScript prints sections "==<name>" followed by their output. Read-only.
func remoteScript() string {
	return `set -u
unit=` + EngineUnit + `
echo ==systemctl; systemctl show "$unit" -p MainPID -p ExecStart -p ActiveState -p NRestarts -p InvocationID --no-pager
pid=$(systemctl show "$unit" -p MainPID --value)
echo ==cmdline; tr '\000' '\n' < /proc/$pid/cmdline 2>/dev/null
sp=$(ls -d ` + VenvGlob + ` 2>/dev/null | head -1)
echo ==distinfo; ls -d "$sp"/vllm-*.dist-info 2>/dev/null
echo ==patchesmd; sha256sum ` + PatchesMD + ` 2>/dev/null
echo ==patches; grep -oE '^- [0-9]{4}-[0-9]{2}-[0-9]{2} [A-Za-z0-9_./-]+\.py' ` + PatchesMD + ` 2>/dev/null | while read -r _ _ f; do
  if [ -f "$sp/$f" ]; then printf '%s  %s\n' "$(sha256sum < "$sp/$f" | cut -d' ' -f1)" "$f"; else printf 'MISSING  %s\n' "$f"; fi
done
script=$(systemctl show "$unit" -p ExecStart --value | grep -oE 'path=[^ ;]+' | head -1 | cut -d= -f2)
echo ==launch; [ -n "$script" ] && sha256sum "$script"
echo ==helpers; sha256sum /models/run/try-serve.sh /models/run/env.sh 2>/dev/null
echo ==ckpt; cd ` + Checkpoint + ` && sha256sum config.json hf_quant_config.json model.safetensors.index.json generation_config.json chat_template.jinja tokenizer_config.json 2>/dev/null
echo ==sizes; stat -c '%s %n' ` + Checkpoint + `/*.safetensors 2>/dev/null
echo ==quant; grep -oE '"quant_algo": *"[^"]*"' ` + Checkpoint + `/config.json 2>/dev/null | head -1
echo ==gen; cat ` + Checkpoint + `/generation_config.json 2>/dev/null
echo ==effort; grep -oE 'set effort_map = \{[^}]*\}' ` + Checkpoint + `/chat_template.jinja 2>/dev/null | head -1
echo ==effortdefault; grep -oE 'else [0-9.]+ -%\}' ` + Checkpoint + `/chat_template.jinja 2>/dev/null | head -1
echo ==kvline; grep 'GPU KV cache size' ` + EngineLog + ` 2>/dev/null | tail -1
echo ==cfgline; grep 'with config:' ` + EngineLog + ` 2>/dev/null | tail -1 | cut -c1-8000
echo ==gpus; nvidia-smi --query-gpu=index,name,memory.total,driver_version --format=csv,noheader,nounits 2>/dev/null
echo ==cpu; grep -m1 'model name' /proc/cpuinfo | cut -d: -f2-
echo ==nproc; nproc
echo ==kernel; uname -r
echo ==mem; grep MemTotal /proc/meminfo
echo ==end
`
}

// Facts are what the container reported, by section.
type Facts map[string][]string

func (f Facts) first(k string) string {
	if l := f[k]; len(l) > 0 {
		return strings.TrimSpace(l[0])
	}
	return ""
}

// RemoteFacts runs the read-only script in the inference container.
func RemoteFacts(timeout time.Duration) (Facts, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "incus", "exec", "-T", IncusTarget, "--project", IncusProject, "--", "sh", "-c",
		remoteScript())
	out, err := cmd.Output()
	if err != nil {
		msg := ""
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return nil, string(out), fmt.Errorf("incus exec: %v %s", err, msg)
	}
	f := Facts{}
	cur := ""
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "==") {
			cur = strings.TrimPrefix(line, "==")
			f[cur] = f[cur][:0]
			continue
		}
		if cur != "" && line != "" {
			f[cur] = append(f[cur], line)
		}
	}
	if _, ok := f["end"]; !ok {
		return f, string(out), fmt.Errorf("incus exec: output ended early")
	}
	return f, string(out), nil
}

// Models is GET /v1/models through the relay (a plain GET, not a model request).
func Models(timeout time.Duration) (map[string]any, error) {
	if Relay == "" {
		return nil, fmt.Errorf("no relay set (the runner sets the run's own relay)")
	}
	cl := &http.Client{Timeout: timeout}
	resp, err := cl.Get(Relay + "/v1/models")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GET /v1/models: %s", resp.Status)
	}
	var m map[string]any
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	return m, dec.Decode(&m)
}

// EngineCounters reads a few vLLM counters through the relay's /metrics (a plain GET, not a model request).
func EngineCounters(timeout time.Duration) map[string]float64 {
	if Relay == "" {
		return nil
	}
	cl := &http.Client{Timeout: timeout}
	resp, err := cl.Get(Relay + "/metrics")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	want := map[string]bool{"vllm:generation_tokens_total": true, "vllm:prompt_tokens_total": true,
		"vllm:num_requests_running": true, "vllm:num_requests_waiting": true, "vllm:num_preemptions_total": true,
		"vllm:request_success_total": true, "vllm:kv_cache_usage_perc": true}
	out := map[string]float64{}
	re := regexp.MustCompile(`^(vllm:[a-z_]+)(\{[^}]*\})?\s+([0-9.eE+-]+)$`)
	for _, line := range strings.Split(b.String(), "\n") {
		m := re.FindStringSubmatch(line)
		if m == nil || !want[m[1]] {
			continue
		}
		if v, err := strconv.ParseFloat(m[3], 64); err == nil {
			out[m[1]] += v
		}
	}
	return out
}

func flag(argv []string, name string) string {
	for i, a := range argv {
		if a == name && i+1 < len(argv) {
			return argv[i+1]
		}
		if strings.HasPrefix(a, name+"=") {
			return strings.TrimPrefix(a, name+"=")
		}
	}
	return ""
}

func hasArg(argv []string, name string) bool {
	for _, a := range argv {
		if a == name {
			return true
		}
	}
	return false
}

func cfg(line, key string) string {
	m := regexp.MustCompile(`[ ,]` + regexp.QuoteMeta(key) + `=([^,]+)`).FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

func intOrNil(s string) any {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	return nil
}

func shaLines(lines []string) map[string]string {
	out := map[string]string{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) == 2 {
			out[strings.TrimPrefix(f[1], "/models/")] = f[0]
		}
	}
	return out
}

func strOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func shaOrNil(s string) any {
	if len(s) == 64 {
		return s
	}
	return nil
}

// Missing collects null-rule entries.
type Missing struct{ Entries []map[string]any }

// Add records a null.
func (m *Missing) Add(field, reason string) {
	m.Entries = append(m.Entries, map[string]any{"field": field, "reason": reason})
}

// Block builds the serving block from the container facts and the /v1/models answer.
func Block(f Facts, models map[string]any, miss *Missing) map[string]any {
	argv := f["cmdline"]
	cfgLine := f.first("cfgline")
	sys := map[string]string{}
	for _, l := range f["systemctl"] {
		if k, v, ok := strings.Cut(l, "="); ok {
			sys[k] = v
		}
	}
	var tp, ep any
	if len(argv) > 0 {
		tp = intOrNil(flag(argv, "--tensor-parallel-size"))
		ep = int64(1)
		if hasArg(argv, "--enable-expert-parallel") {
			ep = tp
		}
	}
	dtype, kvd := cfg(cfgLine, "dtype"), cfg(cfgLine, "kv_cache_dtype")
	var kvDtype any
	switch {
	case kvd == "auto" && strings.Contains(dtype, "bfloat16"):
		kvDtype = "bf16"
	case kvd == "auto" && dtype != "":
		kvDtype = dtype
	case kvd != "":
		kvDtype = kvd
	}
	var kvTokens any
	if m := regexp.MustCompile(`GPU KV cache size: ([\d,]+) tokens`).FindStringSubmatch(f.first("kvline")); m != nil {
		kvTokens = intOrNil(m[1])
	}
	engineVersion := ""
	if d := f.first("distinfo"); d != "" {
		base := d[strings.LastIndex(d, "/")+1:]
		engineVersion = strings.TrimSuffix(strings.TrimPrefix(base, "vllm-"), ".dist-info")
	}
	var engineCommit any
	if m := regexp.MustCompile(`\+g([0-9a-f]+)`).FindStringSubmatch(engineVersion); m != nil {
		engineCommit = m[1]
	}
	patches := []any{}
	var patchLines []string
	allPatches := true
	for i, l := range f["patches"] {
		h, name, _ := strings.Cut(l, "  ")
		if h == "MISSING" {
			allPatches = false
			patches = append(patches, map[string]any{"name": name, "sha256": nil})
			miss.Add(fmt.Sprintf("serving.patches[%d].sha256", i), "patched file not found in the venv")
			continue
		}
		patches = append(patches, map[string]any{"name": name, "sha256": h})
		patchLines = append(patchLines, h+"  "+name+"\n")
	}
	var patchSet any
	if allPatches && len(patchLines) > 0 {
		sort.Slice(patchLines, func(i, j int) bool {
			return strings.SplitN(patchLines[i], "  ", 2)[1] < strings.SplitN(patchLines[j], "  ", 2)[1]
		})
		sum := sha256.Sum256([]byte(strings.Join(patchLines, "")))
		patchSet = hex.EncodeToString(sum[:])
	}
	launch := ""
	if l := strings.Fields(f.first("launch")); len(l) == 2 {
		launch = l[0]
	}
	ck := shaLines(f["ckpt"])
	var ckSHA any
	if len(ck) == 6 {
		var lines []string
		for k, v := range ck {
			lines = append(lines, v+"  "+k+"\n")
		}
		for _, l := range f["sizes"] {
			if sz, name, ok := strings.Cut(l, " "); ok {
				lines = append(lines, "size "+sz+"  "+name[strings.LastIndex(name, "/")+1:]+"\n")
			}
		}
		sort.Strings(lines)
		sum := sha256.Sum256([]byte(strings.Join(lines, "")))
		ckSHA = hex.EncodeToString(sum[:])
	}
	var quant any
	if m := regexp.MustCompile(`"([^"]*)"$`).FindStringSubmatch(f.first("quant")); m != nil {
		quant = strings.ToLower(m[1])
	}
	gen := map[string]any{}
	_ = json.Unmarshal([]byte(strings.Join(f["gen"], "\n")), &gen)
	var effort any
	if e := f.first("effort"); e != "" {
		var em map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(e, "set effort_map = ")), &em) == nil {
			effort = em
		}
	}
	effortDefault := ""
	if m := regexp.MustCompile(`else ([0-9.]+)`).FindStringSubmatch(f.first("effortdefault")); m != nil {
		effortDefault = m[1]
	}
	var mlist []any
	if models != nil {
		mlist, _ = models["data"].([]any)
	}
	var maxLen, ckpt any
	var ids []any
	for i, x := range mlist {
		m, _ := x.(map[string]any)
		if m == nil {
			continue
		}
		ids = append(ids, m["id"])
		if i == 0 {
			if v, ok := m["max_model_len"].(json.Number); ok {
				maxLen, _ = v.Int64()
			}
			ckpt = m["root"]
		}
	}
	if ckpt == nil && len(argv) > 0 {
		ckpt = strOrNil(flag(argv, "serve"))
	}
	var gpus []any
	for _, l := range f["gpus"] {
		p := strings.Split(l, ",")
		if len(p) != 4 {
			continue
		}
		mib, _ := strconv.ParseFloat(strings.TrimSpace(p[2]), 64)
		gpus = append(gpus, map[string]any{"index": intOrNil(p[0]),
			"model":    strings.TrimPrefix(strings.TrimSpace(p[1]), "NVIDIA GeForce "),
			"vram_gib": float64(int(mib/1024*100+0.5)) / 100, "driver": strings.TrimSpace(p[3])})
	}
	var asyncSched, cudaGraphs, prefix, lmOnly any
	if len(argv) > 0 {
		if hasArg(argv, "--no-async-scheduling") {
			asyncSched = false
		} else if hasArg(argv, "--async-scheduling") {
			asyncSched = true
		}
		lmOnly = hasArg(argv, "--language-model-only")
	}
	switch cfg(cfgLine, "enforce_eager") {
	case "True":
		cudaGraphs = false
	case "False":
		cudaGraphs = true
	}
	switch cfg(cfgLine, "enable_prefix_caching") {
	case "True":
		prefix = true
	case "False":
		prefix = false
	}
	var spec any
	if sc := cfg(cfgLine, "speculative_config"); sc != "" && sc != "None" {
		spec = map[string]any{"method": nil, "draft": sc, "num_tokens": nil, "lossless_shown": false}
		miss.Add("serving.speculative_decoding.method", "not parsed from the engine config line")
		miss.Add("serving.speculative_decoding.num_tokens", "not parsed from the engine config line")
	} else if sc == "None" {
		miss.Add("serving.speculative_decoding", "not used: speculative_config=None")
	}
	num := func(k string) any {
		if v, ok := gen[k].(float64); ok {
			return v
		}
		return nil
	}
	launchArgv := []any{}
	for _, a := range RedactArgv(argv) {
		launchArgv = append(launchArgv, a)
	}
	var launchArgvV any = launchArgv
	if len(argv) == 0 {
		launchArgvV = nil
	}
	chatTpl := ck["chat_template.jinja"]
	s := map[string]any{
		"kind":                   "local",
		"engine":                 strOrNil(map[bool]string{true: "vllm"}[engineVersion != ""]),
		"engine_version":         strOrNil(engineVersion),
		"engine_commit":          engineCommit,
		"patches":                patches,
		"patch_set_sha256":       patchSet,
		"launch_script_sha256":   shaOrNil(launch),
		"launch_argv":            launchArgvV,
		"checkpoint":             ckpt,
		"checkpoint_sha256":      ckSHA,
		"quantisation":           quant,
		"tensor_parallel":        tp,
		"expert_parallel":        ep,
		"pipeline_parallel":      intOrNil(cfg(cfgLine, "pipeline_parallel_size")),
		"kv_dtype":               kvDtype,
		"kv_cache_bytes":         intOrNil(flag(argv, "--kv-cache-memory-bytes")),
		"kv_cache_tokens":        kvTokens,
		"max_model_len":          maxLen,
		"max_num_seqs":           intOrNil(flag(argv, "--max-num-seqs")),
		"max_num_batched_tokens": intOrNil(flag(argv, "--max-num-batched-tokens")),
		"async_scheduling":       asyncSched,
		"cuda_graphs":            cudaGraphs,
		"prefix_caching":         prefix,
		"speculative_decoding":   spec,
		"language_model_only":    lmOnly,
		"sampling": map[string]any{
			"sent": map[string]any{"temperature": nil, "top_p": nil, "top_k": nil, "min_p": nil, "max_tokens": nil},
			"server_default": map[string]any{"temperature": num("temperature"), "top_p": num("top_p"),
				"top_k": num("top_k"), "min_p": num("min_p"), "max_tokens": nil},
			"source": "server_default from the checkpoint's generation_config.json; sent is not captured on the wire " +
				"before the relay capture of RFC-0016",
		},
		"reasoning_effort_map": map[string]any{
			"parameter": "reasoning_effort",
			"levels":    effort,
			"source": "chat_template.jinja sha256 " + chatTpl + "; default when none is sent: " + effortDefault +
				"; omp sends --thinking as reasoning_effort (models.yml compat.supportsReasoningEffort)",
		},
		"relay": map[string]any{"route": strings.TrimPrefix(Relay, "http://") + " on the build host > one `incus exec` " +
			"pump per connection > container 127.0.0.1:8000", "auth": "none", "hops": int64(2)},
		"gpus":            gpus,
		"models_endpoint": map[string]any{"url": Relay + "/v1/models", "ids": ids, "max_model_len": maxLen},
		"api":             nil,
	}
	if gpus == nil {
		s["gpus"] = nil
	}
	if ids == nil {
		s["models_endpoint"].(map[string]any)["ids"] = nil
	}
	miss.Add("serving.api", "not applicable: local engine")
	for _, k := range []string{"temperature", "top_p", "top_k", "min_p", "max_tokens"} {
		miss.Add("serving.sampling.sent."+k, "not captured on the wire (relay capture is RFC-0016); see the harness profile")
		if s["sampling"].(map[string]any)["server_default"].(map[string]any)[k] == nil {
			miss.Add("serving.sampling.server_default."+k, "not in generation_config.json; the engine's built-in default applies")
		}
	}
	return s
}

// ApplySentSampling populates serving.sampling.sent from the first observed `sent_sampling`
// object recorded in the run's lmark-relay JSONL log, updating missing reasons accurately.
func ApplySentSampling(block map[string]any, relayLogPath string, miss *Missing) {
	if block == nil || relayLogPath == "" {
		return
	}
	f, err := os.Open(relayLogPath)
	if err != nil {
		return
	}
	defer f.Close()
	type samplingWire struct {
		Temperature     *float64 `json:"temperature"`
		TopP            *float64 `json:"top_p"`
		TopK            *float64 `json:"top_k"`
		MinP            *float64 `json:"min_p"`
		MaxTokens       *int64   `json:"max_tokens"`
		ReasoningEffort string   `json:"reasoning_effort"`
	}
	type relayLine struct {
		Ev           string        `json:"ev"`
		Method       string        `json:"method"`
		SentSampling *samplingWire `json:"sent_sampling"`
	}
	var found *samplingWire
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var rl relayLine
		if json.Unmarshal(sc.Bytes(), &rl) != nil {
			continue
		}
		if rl.Ev == "req" && rl.Method == "POST" && rl.SentSampling != nil {
			found = rl.SentSampling
			break
		}
	}
	if found == nil {
		return
	}
	sampling, ok := block["sampling"].(map[string]any)
	if !ok {
		return
	}
	sent, ok := sampling["sent"].(map[string]any)
	if !ok {
		return
	}
	vals := map[string]any{
		"temperature": nil,
		"top_p":       nil,
		"top_k":       nil,
		"min_p":       nil,
		"max_tokens":  nil,
	}
	if found.Temperature != nil {
		vals["temperature"] = *found.Temperature
	}
	if found.TopP != nil {
		vals["top_p"] = *found.TopP
	}
	if found.TopK != nil {
		vals["top_k"] = *found.TopK
	}
	if found.MinP != nil {
		vals["min_p"] = *found.MinP
	}
	if found.MaxTokens != nil {
		vals["max_tokens"] = *found.MaxTokens
	}
	for k, v := range vals {
		sent[k] = v
	}
	sampling["source"] = "server_default from generation_config.json; sent captured on the wire by lmark-relay"
	if miss == nil {
		return
	}
	// Replace stale "not captured on the wire" entries for serving.sampling.sent.*
	kept := miss.Entries[:0]
	for _, entry := range miss.Entries {
		field, _ := entry["field"].(string)
		if strings.HasPrefix(field, "serving.sampling.sent.") {
			continue
		}
		kept = append(kept, entry)
	}
	miss.Entries = kept
	for _, k := range []string{"temperature", "top_p", "top_k", "min_p", "max_tokens"} {
		if sent[k] == nil {
			miss.Add("serving.sampling.sent."+k, "not sent on the wire by the harness; engine default applies")
		}
	}
}

// UnitState is the systemd state of the engine unit from the facts (for the record's logs).
func UnitState(f Facts) map[string]string {
	out := map[string]string{}
	for _, l := range f["systemctl"] {
		if k, v, ok := strings.Cut(l, "="); ok && k != "ExecStart" {
			out[k] = v
		}
	}
	return out
}

// Hardware is the inference host as the container sees it, and what it cannot see.
func Hardware(f Facts, gpus any, miss *Missing) map[string]any {
	threads := f.first("nproc")
	mem := f.first("mem")
	miss.Add("hosts.inference.cpu_threads", "the container sees "+threads+" threads (its limit), not the host's")
	miss.Add("hosts.inference.ram_gib", "the container sees "+strings.Join(strings.Fields(mem), " ")+
		" (its limit), not the host's RAM")
	miss.Add("hosts.inference.software.os", "the container shows its own OS, not the host's")
	kernel := strOrNil(f.first("kernel"))
	if kernel == nil {
		miss.Add("hosts.inference.software.kernel", "not read from the container")
	}
	cpu := strOrNil(f.first("cpu"))
	if cpu == nil {
		miss.Add("hosts.inference.cpu", "not read from the container")
	}
	return map[string]any{"alias": "inference-01", "cpu": cpu, "cpu_threads": nil, "ram_gib": nil,
		"software": map[string]any{"os": nil, "kernel": kernel}, "gpus": gpus}
}

var secretArg = regexp.MustCompile(`(?i)(key|token|secret|passw|credential)`)

// RedactArgv replaces the value of any secret-looking flag (--api-key X, --hf-token=X) with a placeholder.
func RedactArgv(argv []string) []string {
	out := make([]string, len(argv))
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		out[i] = a
		if !strings.HasPrefix(a, "--") || !secretArg.MatchString(a) {
			continue
		}
		if k, _, ok := strings.Cut(a, "="); ok {
			out[i] = k + "=<redacted by lmark>"
		} else if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "--") {
			out[i+1] = "<redacted by lmark>"
			i++
		}
	}
	return out
}
