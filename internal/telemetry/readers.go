package telemetry

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- GPU sampler (nvidia-smi.csv)

type gpuSample struct {
	t              float64
	powerW, memMiB *float64
	utilPct        *float64
}

var numPrefix = regexp.MustCompile(`^\s*([-+]?\d+(?:\.\d+)?)`)

func csvNum(s string) *float64 {
	m := numPrefix.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return nil
	}
	return &v
}

// readNvidia parses nvidia-smi --format=csv output: timestamp (container local time), index, power.draw,
// memory.used, utilization.gpu. Times come out on the host clock.
func readNvidia(path string, utcOffset, clockOffset float64) map[int][]gpuSample {
	cards := map[int][]gpuSample{}
	f, err := os.Open(path)
	if err != nil {
		return cards
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ",")
		if len(parts) < 5 {
			continue
		}
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if parts[0] == "" || parts[0][0] < '0' || parts[0][0] > '9' {
			continue
		}
		ts, err := time.ParseInLocation("2006/01/02 15:04:05.000", parts[0], time.UTC)
		if err != nil {
			continue
		}
		idx, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		t := epoch(ts) - utcOffset - clockOffset
		cards[idx] = append(cards[idx], gpuSample{t, csvNum(parts[2]), csvNum(parts[3]), csvNum(parts[4])})
	}
	for _, v := range cards {
		sort.SliceStable(v, func(i, j int) bool { return v[i].t < v[j].t })
	}
	return cards
}

func sortedCards(cards map[int][]gpuSample) []int {
	var idx []int
	for k := range cards {
		idx = append(idx, k)
	}
	sort.Ints(idx)
	return idx
}

// ---------------------------------------------------------------- relay log (JSONL from cmd/lmark-relay)

type relayUsage struct {
	PromptTokens     *int64 `json:"prompt_tokens"`
	CompletionTokens *int64 `json:"completion_tokens"`
	CachedTokens     *int64 `json:"cached_tokens"`
	ReasoningTokens  *int64 `json:"reasoning_tokens"`
	TotalTokens      *int64 `json:"total_tokens"`
}

// relayReq is one HTTP request record of the relay log.
type relayReq struct {
	N            *int64      `json:"n"`
	Method       string      `json:"method"`
	Path         string      `json:"path"`
	Status       *int        `json:"status"`
	TStart       *float64    `json:"t_start"`
	TSent        *float64    `json:"t_sent"`
	TResp        *float64    `json:"t_resp"`
	TFirstBody   *float64    `json:"t_first_body"`
	TEnd         *float64    `json:"t_end"`
	ReqBody      *int64      `json:"req_body"`
	RespBody     *int64      `json:"resp_body"`
	Complete     bool        `json:"complete"`
	ID           string      `json:"id"`
	Usage        *relayUsage `json:"usage"`
	FinishReason string      `json:"finish_reason"`
	SSEDone      bool        `json:"sse_done"`
	Dropped      string      `json:"-"` // "drop" or "abort" when the connection closed with this request in flight
}

type relayEvent struct {
	Ev     string          `json:"ev"`
	T      float64         `json:"t"`
	C      *int64          `json:"c"`
	Side   string          `json:"side"`
	How    string          `json:"how"`
	PumpRC *int            `json:"pump_rc"`
	Req    *relayReq       `json:"req"`
	PID    *int64          `json:"pid"`
	Prev   json.RawMessage `json:"prev"`
	Active *int            `json:"active"`
	relayReq
	raw json.RawMessage
}

type relayLog struct{ events []relayEvent }

func loadRelayLog(path string) *relayLog {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseRelayLog(f)
}

func parseRelayLog(r io.Reader) *relayLog {
	l := &relayLog{}
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var e relayEvent
			if json.Unmarshal(line, &e) == nil && e.Ev != "" && e.T > 0 {
				e.raw = append(json.RawMessage(nil), line...)
				l.events = append(l.events, e)
			}
		}
		if err != nil {
			break
		}
	}
	return l
}

func (l *relayLog) of(kind string, ta, tb float64) []relayEvent {
	var out []relayEvent
	for _, e := range l.events {
		if e.Ev == kind && e.T >= ta && e.T <= tb {
			out = append(out, e)
		}
	}
	return out
}

// requests returns model requests (POST) that started in [ta, tb], completed or not (drops and aborts included).
func (l *relayLog) requests(ta, tb float64) []relayReq {
	var out []relayReq
	for _, e := range l.events {
		var r relayReq
		switch {
		case e.Ev == "req":
			r = e.relayReq
		case (e.Ev == "drop" || e.Ev == "abort") && e.Req != nil:
			r = *e.Req
			r.Dropped = e.Ev
		default:
			continue
		}
		if r.Method == "POST" && r.TStart != nil && *r.TStart >= ta && *r.TStart <= tb {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return *out[i].TStart < *out[j].TStart })
	return out
}

// ---------------------------------------------------------------- engine log stream (engine-log-stream.txt)

var vllmTS = regexp.MustCompile(`\b(?:DEBUG|INFO|WARNING|ERROR|CRITICAL) (\d\d)-(\d\d) (\d\d):(\d\d):(\d\d)\b`)

// vllmTime reads the `INFO MM-DD HH:MM:SS` stamp of a vLLM line (container local time, no year, 1 s).
func vllmTime(line string, year int, utcOffset, clockOffset float64) *float64 {
	m := vllmTS.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	ts, err := time.ParseInLocation("2006-01-02 15:04:05",
		sprintf("%04d-%s-%s %s:%s:%s", year, m[1], m[2], m[3], m[4], m[5]), time.UTC)
	if err != nil {
		return nil
	}
	return ptr(epoch(ts) - utcOffset - clockOffset)
}

type logLine struct {
	t    *float64
	src  string // "backlog", "live" or "meta"
	text string
}

type engineStream struct{ lines []logLine }

// loadEngineStream reads the stamped stream: `<host epoch> <line>`. Backlog lines (from before Start) carry the
// time of the last vLLM stamp seen; live lines carry the host receive time.
func loadEngineStream(path string, year int, utcOffset, clockOffset float64) *engineStream {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	s := &engineStream{}
	mode := "pre"
	var lastTS *float64
	skipPartial := false
	br := bufio.NewReader(f)
	for {
		raw, err := br.ReadString('\n')
		line := strings.TrimRight(raw, "\r\n")
		if raw != "" {
			var ht *float64
			text := line
			if sp := strings.IndexByte(line, ' '); sp > 0 {
				if v, e := strconv.ParseFloat(line[:sp], 64); e == nil {
					ht, text = &v, line[sp+1:]
				}
			}
			switch {
			case strings.HasPrefix(text, "##lmark backlog"):
				mode = "backlog"
				skipPartial = !strings.Contains(text, "from=0")
				s.lines = append(s.lines, logLine{ht, "meta", text})
			case strings.HasPrefix(text, "##lmark live"):
				mode = "live"
				s.lines = append(s.lines, logLine{ht, "meta", text})
			case strings.HasPrefix(text, "##lmark stream-end"):
				s.lines = append(s.lines, logLine{ht, "meta", text})
			case mode == "backlog":
				if skipPartial { // the backlog starts mid-line
					skipPartial = false
					break
				}
				if text == "" {
					break
				}
				if vt := vllmTime(text, year, utcOffset, clockOffset); vt != nil {
					lastTS = vt
				}
				s.lines = append(s.lines, logLine{lastTS, "backlog", text})
			default:
				s.lines = append(s.lines, logLine{ht, "live", text})
			}
		}
		if err != nil {
			break
		}
	}
	return s
}

func (s *engineStream) window(ta, tb float64) []logLine {
	var out []logLine
	if s == nil {
		return nil
	}
	for _, l := range s.lines {
		if l.src != "meta" && l.t != nil && *l.t >= ta && *l.t <= tb {
			out = append(out, l)
		}
	}
	return out
}

func (s *engineStream) meta(prefix string, last bool) *float64 {
	if s == nil {
		return nil
	}
	var found *float64
	for _, l := range s.lines {
		if l.src == "meta" && strings.HasPrefix(l.text, prefix) {
			found = l.t
			if !last {
				return found
			}
		}
	}
	return found
}

var (
	reEngineStart = regexp.MustCompile(`non-default args:|vLLM API server version`)
	reOOM         = regexp.MustCompile(`(?i)CUDA out of memory|OutOfMemoryError|CUBLAS_STATUS_ALLOC_FAILED|cudaErrorMemoryAllocation|\bout of memory\b`)
	reFatal       = regexp.MustCompile(`(?i)EngineDeadError|Engine core .*(?:died|failed)|EngineCore.*(?:died|exited unexpectedly)|Engine process failed to start|AsyncLLM output_handler failed`)
	reLogReplaced = regexp.MustCompile(`^tail: .*(?:file truncated|has been replaced|has become inaccessible)`)
)

// ---------------------------------------------------------------- build-host kernel log (OOM kills)

var reOOMKill = regexp.MustCompile(`Out of memory: Killed process (\d+) \(([^)]*)\)|oom-kill:.*task=([^,]+),pid=(\d+)|Memory cgroup out of memory: Killed process (\d+) \(([^)]*)\)`)

type oomKill struct {
	t    float64
	pid  int
	name string
}

// hostOOMKills reads the build host's kernel log in [ta, tb]; ok is false when it cannot be read.
func hostOOMKills(cfg Config, ta, tb float64) (kills []oomKill, ok bool) {
	if cfg.HostKernelLog == "" || cfg.HostKernelLog == "off" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cfg.HostKernelLog, "-k", "--since", sprintf("@%d", int64(ta)),
		"--until", sprintf("@%d", int64(tb)+1), "-o", "short-unix", "--no-pager", "-q").Output()
	if err != nil {
		if ee, isExit := err.(*exec.ExitError); !isExit || ee.ExitCode() != 1 {
			return nil, false
		}
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		m := reOOMKill.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		sp := strings.IndexByte(line, ' ')
		if sp < 0 {
			continue
		}
		t, err := strconv.ParseFloat(line[:sp], 64)
		if err != nil {
			continue
		}
		pid, name := m[1]+m[4]+m[5], m[2]+m[3]+m[6]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		p, _ := strconv.Atoi(pid)
		kills = append(kills, oomKill{t, p, name})
	}
	return kills, true
}
