package telemetry

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	ArtifactPrepareBoundary = "artifacts/serving/snapshot-at-prepare.json"
	ArtifactEndBoundary     = "artifacts/serving/snapshot-at-end.json"
	ArtifactCrashEvidence   = "artifacts/telemetry/crash-evidence.json"
)

// Boundary records the read-only observations made before warm-up or after run teardown.
type Boundary struct {
	StartedAt  time.Time         `json:"started_at"`
	CapturedAt time.Time         `json:"captured_at"`
	Unit       map[string]string `json:"unit,omitempty"`
	UnitAfter  map[string]string `json:"unit_after,omitempty"`
	UnitError  string            `json:"unit_error,omitempty"`
	Metrics    *probeScrape      `json:"metrics,omitempty"`
	Log        *LogCounters      `json:"log,omitempty"`
	Error      string            `json:"error,omitempty"`
}

type LogCounters struct {
	File  string `json:"file"`
	Bytes int64  `json:"bytes"`
	Head  string `json:"head_sha256,omitempty"`
	OOM   *int64 `json:"oom_lines"`
	Fatal *int64 `json:"fatal_lines"`
	Error string `json:"error,omitempty"`
}

// ReadBoundary uses W2's probe transport, with one GET /metrics and two unit reads
// around it. It returns partial observations with their errors.
func ReadBoundary(cfg Config) Boundary {
	var b Boundary
	start := time.Now().UTC()
	p, err := startProbe(cfg, 25*time.Second)
	if err == nil {
		var answer string
		answer, err = p.ask("boundary")
		if err == nil {
			err = json.Unmarshal([]byte(answer), &b)
		}
		p.close()
	}
	b.StartedAt, b.CapturedAt = start, time.Now().UTC()
	if err != nil {
		b.Error = errText(err)
	}
	return b
}

// UnitRestarts compares both the invocation and the automatic restart count.
func UnitRestarts(a, b map[string]string) *int64 {
	x, xe := strconv.ParseInt(a["NRestarts"], 10, 64)
	y, ye := strconv.ParseInt(b["NRestarts"], 10, 64)
	counts := xe == nil && ye == nil && x >= 0 && y >= 0
	if counts && y > x {
		return i64(y - x)
	}
	left, right := unitInvocation(a), unitInvocation(b)
	if (left != "" && right != "" && left != right) || (counts && x != y) {
		return i64(1)
	}
	if left == "" || right == "" || !counts {
		return nil
	}
	return i64(0)
}

func unitInvocation(u map[string]string) string {
	if strings.Trim(u["InvocationID"], "0") == "" {
		return ""
	}
	return u["InvocationID"]
}

func (b Boundary) Invocation() string { return unitInvocation(b.Unit) }

func unitFailed(u map[string]string) bool {
	state, result := u["ActiveState"], u["Result"]
	return state == "failed" || (result != "" && result != "success")
}

func healthy(u map[string]string) bool {
	return u["LoadState"] == "loaded" && u["ActiveState"] == "active" && u["Result"] == "success"
}

func (b Boundary) stableUnit() bool {
	restarts := UnitRestarts(b.Unit, b.UnitAfter)
	return b.Error == "" && b.UnitError == "" && restarts != nil && *restarts == 0 &&
		healthy(b.Unit) && healthy(b.UnitAfter)
}

func positive(n *int64) bool { return n != nil && *n > 0 }

// Restarts also detects changes during each snapshot rather than treating a mixed
// scrape as a clean observation.
func (a Boundary) Restarts(b Boundary) *int64 {
	between := UnitRestarts(a.UnitAfter, b.Unit)
	for _, delta := range []*int64{between, UnitRestarts(a.Unit, a.UnitAfter), UnitRestarts(b.Unit, b.UnitAfter)} {
		if positive(delta) {
			return delta
		}
	}
	if a.stableUnit() && b.stableUnit() && between != nil {
		return i64(0)
	}
	return nil
}

func logDelta(a, b *LogCounters, pick func(*LogCounters) *int64) *int64 {
	if a == nil || b == nil || a.Error != "" || b.Error != "" || a.File == "" ||
		a.File != b.File || a.Bytes < 0 || b.Bytes < a.Bytes || (a.Head != "" && a.Head != b.Head) {
		return nil
	}
	x, y := pick(a), pick(b)
	if x == nil || y == nil || *x < 0 || *y < *x {
		return nil
	}
	return i64(*y - *x)
}

func (a Boundary) OOMs(b Boundary) *int64 {
	delta := logDelta(a.Log, b.Log, func(l *LogCounters) *int64 { return l.OOM })
	if !positive(delta) && (b.Unit["Result"] == "oom-kill" || b.UnitAfter["Result"] == "oom-kill") {
		return i64(1)
	}
	return delta
}

func (a Boundary) Crashes(b Boundary) *int64 {
	restarts := a.Restarts(b)
	fatal := logDelta(a.Log, b.Log, func(l *LogCounters) *int64 { return l.Fatal })
	if positive(restarts) {
		return restarts
	}
	if positive(fatal) ||
		unitFailed(a.Unit) || unitFailed(a.UnitAfter) || unitFailed(b.Unit) || unitFailed(b.UnitAfter) {
		return i64(1)
	}
	if restarts == nil || fatal == nil {
		return nil
	}
	return i64(0)
}

// counterDelta checks each retained label series for resets and disappearance.
// Prometheus may create an HTTP label series lazily on its first request.
func (a Boundary) counterDelta(b Boundary, family string, postOnly bool) *int64 {
	restarts := UnitRestarts(a.Unit, b.Unit)
	if !a.stableUnit() || !b.stableUnit() || restarts == nil || *restarts != 0 || a.Metrics == nil || b.Metrics == nil ||
		a.Metrics.Err != "" || b.Metrics.Err != "" {
		return nil
	}
	x, y := a.Metrics.V, b.Metrics.V
	if left, right := x["process_start_time_seconds"], y["process_start_time_seconds"]; left != nil && right != nil && *left != *right {
		return nil
	}
	match := func(k string) bool { return k == family || strings.HasPrefix(k, family+"{") }
	wanted := func(k string) bool {
		if !postOnly {
			return true
		}
		_, labels, _ := strings.Cut(k, "{")
		for _, label := range strings.Split(strings.TrimSuffix(labels, "}"), ",") {
			if label == "method=POST" {
				return true
			}
		}
		return false
	}
	first, last := false, false
	incomplete := false
	var delta int64
	for k := range x {
		if match(k) {
			first = true
			if wanted(k) && y[k] == nil {
				incomplete = true
			}
		}
	}
	for k, v := range y {
		if !match(k) {
			continue
		}
		last = true
		if !wanted(k) {
			continue
		}
		current, ok := asCount(v)
		if !ok {
			incomplete = true
			continue
		}
		var previous int64
		if v, existed := x[k]; existed {
			if previous, ok = asCount(v); !ok {
				incomplete = true
				continue
			}
		} else if !postOnly {
			incomplete = true
			continue
		}
		if current < previous || current-previous > math.MaxInt64-delta {
			incomplete = true
			continue
		}
		delta += current - previous
	}
	if first && last && (!incomplete || delta > 0) {
		return i64(delta)
	}
	return nil
}

func asCount(v *float64) (int64, bool) {
	if v == nil || *v < 0 || *v >= math.Exp2(53) || math.Trunc(*v) != *v {
		return 0, false
	}
	return int64(*v), true
}

func (a Boundary) Preemptions(b Boundary) *int64 {
	return a.counterDelta(b, kPreempt, false)
}

// ForeignRequests uses POSTs for a verified zero. Completed requests are a
// fallback for detecting positive foreign load, since they undercount POSTs.
func (a Boundary) ForeignRequests(b Boundary) *int64 {
	posts := a.counterDelta(b, kHTTP, true)
	if completed := a.counterDelta(b, kSuccess, false); !positive(posts) && positive(completed) {
		return completed
	}
	return posts
}

func (b Boundary) Idle() *bool {
	if b.Metrics == nil || b.Metrics.Err != "" {
		return nil
	}
	complete := true
	for _, family := range []string{kRunning, kWaiting} {
		observed := false
		for k, v := range b.Metrics.V {
			if k != family && !strings.HasPrefix(k, family+"{") {
				continue
			}
			if n, ok := asCount(v); ok {
				if n > 0 {
					idle := false
					return &idle
				}
				observed = true
			} else {
				complete = false
			}
		}
		complete = complete && observed
	}
	if complete {
		idle := true
		return &idle
	}
	return nil
}
