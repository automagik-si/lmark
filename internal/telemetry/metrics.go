package telemetry

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strings"
)

// Engine metric names as this vLLM build (0.34.1rc1.dev230) exports them, after the scraper drops the `engine`
// and `model_name` labels and keeps the others in the key: `name{k=v,...}` with labels sorted.
const (
	kPrompt   = "vllm:prompt_tokens_total"
	kCached   = "vllm:prompt_tokens_cached_total"
	kComputed = "vllm:prompt_tokens_by_source_total{source=local_compute}"
	kGen      = "vllm:generation_tokens_total"
	kIter     = "vllm:iteration_tokens_total_sum"
	kPreempt  = "vllm:num_preemptions_total"
	kKV       = "vllm:kv_cache_usage_perc"
	kRunning  = "vllm:num_requests_running"
	kWaiting  = "vllm:num_requests_waiting"
	kHTTP     = "http_requests_total"
	kSuccess  = "vllm:request_success_total"
	kPStart   = "process_start_time_seconds"
)

// scrapeLine is one line of vllm-metrics.jsonl (written by the container-side scraper, see remote.go).
type scrapeLine struct {
	Kind string                       `json:"kind"`
	T    *float64                     `json:"t"`
	D    *float64                     `json:"d"`
	Full bool                         `json:"full"`
	V    map[string]*float64          `json:"v"`
	Gone []string                     `json:"gone"`
	Err  *string                      `json:"err"`
	Info map[string]map[string]string `json:"info"`
	Src  string                       `json:"src"`
}

type point struct {
	t float64
	v *float64 // nil: the series disappeared (engine down, or a full sample without it)
}

type timedText struct {
	t    float64
	text string
}

// metricSeries rebuilds the scraper's delta-encoded JSONL into per-series change points on the host clock.
// Delta lines carry only the series that changed; a full line comes every N samples and after any error.
type metricSeries struct {
	off      float64 // container clock - host clock
	points   map[string][]point
	samples  []float64 // host times of good samples, ascending
	errors   []timedText
	headers  []scrapeLine
	badLines int
	state    map[string]*float64
	present  map[string]bool
	buf      []byte
}

func newMetricSeries(clockOffset float64) *metricSeries {
	return &metricSeries{off: clockOffset, points: map[string][]point{}, state: map[string]*float64{},
		present: map[string]bool{}}
}

func loadMetricSeries(path string, clockOffset float64) *metricSeries {
	s := newMetricSeries(clockOffset)
	if b, err := os.ReadFile(path); err == nil {
		s.feed(b)
		s.feed([]byte("\n"))
	}
	return s
}

// feed takes new bytes; complete lines are parsed, a partial last line waits for the next call. It returns the
// number of good samples added.
func (s *metricSeries) feed(data []byte) int {
	s.buf = append(s.buf, data...)
	n := 0
	for {
		i := bytes.IndexByte(s.buf, '\n')
		if i < 0 {
			break
		}
		line := bytes.TrimSpace(s.buf[:i])
		s.buf = s.buf[i+1:]
		if len(line) > 0 && s.line(line) {
			n++
		}
	}
	if len(s.buf) == 0 {
		s.buf = nil
	}
	return n
}

func (s *metricSeries) line(b []byte) bool {
	var rec scrapeLine
	if json.Unmarshal(b, &rec) != nil || rec.T == nil {
		s.badLines++
		return false
	}
	th := *rec.T - s.off
	switch {
	case rec.Kind == "header":
		s.headers = append(s.headers, rec)
		return false
	case rec.Err != nil:
		s.errors = append(s.errors, timedText{th, *rec.Err})
		return false
	}
	if n := len(s.samples); n > 0 && th < s.samples[n-1] {
		th = s.samples[n-1] // keep samples ascending (probe lines can straddle a scraper line by a few ms)
	}
	if rec.Full {
		for k := range s.present {
			if _, ok := rec.V[k]; !ok {
				s.set(k, th, nil)
			}
		}
	}
	for _, k := range rec.Gone {
		s.set(k, th, nil)
	}
	for k, v := range rec.V {
		s.set(k, th, v)
	}
	s.samples = append(s.samples, th)
	return true
}

func (s *metricSeries) set(key string, t float64, v *float64) {
	old, had := s.state[key], s.present[key]
	if had && ((old == nil && v == nil) || (old != nil && v != nil && *old == *v)) {
		return
	}
	s.state[key] = v
	s.present[key] = true
	s.points[key] = append(s.points[key], point{t, v})
}

// keys returns the series named exactly prefix or prefix{...}.
func (s *metricSeries) keys(prefix string) []string {
	var out []string
	for k := range s.points {
		if k == prefix || strings.HasPrefix(k, prefix+"{") {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func (s *metricSeries) sampleAtOrBefore(t float64) *float64 {
	i := sort.SearchFloat64s(s.samples, t)
	if i < len(s.samples) && s.samples[i] == t {
		return ptr(t)
	}
	if i == 0 {
		return nil
	}
	return ptr(s.samples[i-1])
}

func (s *metricSeries) sampleAtOrAfter(t float64) *float64 {
	i := sort.SearchFloat64s(s.samples, t)
	if i >= len(s.samples) {
		return nil
	}
	return ptr(s.samples[i])
}

func (s *metricSeries) samplesIn(ta, tb float64) []float64 {
	i := sort.SearchFloat64s(s.samples, ta)
	j := sort.Search(len(s.samples), func(k int) bool { return s.samples[k] > tb })
	return s.samples[i:j]
}

// idxAfter is the index of the first point with time > t.
func idxAfter(pts []point, t float64) int {
	return sort.Search(len(pts), func(k int) bool { return pts[k].t > t })
}

// value of key as of host time t (its last change point at or before t).
func (s *metricSeries) value(key string, t float64) *float64 {
	pts := s.points[key]
	i := idxAfter(pts, t)
	if i == 0 {
		return nil
	}
	return pts[i-1].v
}

func (s *metricSeries) latest(key string) *float64 { return s.state[key] }

func (s *metricSeries) sumValue(prefix string, t float64, filter func(string) bool) *float64 {
	tot, seen := 0.0, false
	for _, k := range s.keys(prefix) {
		if filter != nil && !filter(k) {
			continue
		}
		if v := s.value(k, t); v != nil {
			tot += *v
			seen = true
		}
	}
	if !seen {
		return nil
	}
	return &tot
}

// increase is the counter increase over (ta, tb], Prometheus style: a drop is a reset and counts from 0.
func (s *metricSeries) increase(key string, ta, tb float64) *float64 {
	pts := s.points[key]
	if len(pts) == 0 {
		return nil
	}
	i, j := idxAfter(pts, ta), idxAfter(pts, tb)
	var prev *float64
	if i > 0 {
		prev = pts[i-1].v
	}
	seen := prev != nil
	inc := 0.0
	for _, p := range pts[i:j] {
		if p.v == nil { // series gone for a while (engine down): keep the last value as the reference
			continue
		}
		seen = true
		if prev == nil {
			prev = p.v
			continue
		}
		if *p.v >= *prev {
			inc += *p.v - *prev
		} else {
			inc += *p.v
		}
		prev = p.v
	}
	if !seen {
		return nil
	}
	return &inc
}

func (s *metricSeries) sumIncrease(prefix string, ta, tb float64, filter func(string) bool) *float64 {
	tot, seen := 0.0, false
	for _, k := range s.keys(prefix) {
		if filter != nil && !filter(k) {
			continue
		}
		if v := s.increase(k, ta, tb); v != nil {
			tot += *v
			seen = true
		}
	}
	if !seen {
		return nil
	}
	return &tot
}

func (s *metricSeries) maxIn(key string, ta, tb float64) *float64 {
	pts := s.points[key]
	if len(pts) == 0 {
		return nil
	}
	var best *float64
	consider := func(v *float64) {
		if v != nil && (best == nil || *v > *best) {
			best = ptr(*v)
		}
	}
	consider(s.value(key, ta))
	for _, p := range pts[idxAfter(pts, ta):idxAfter(pts, tb)] {
		consider(p.v)
	}
	return best
}

type change struct {
	t        float64
	old, new *float64
}

func (s *metricSeries) changes(key string, ta, tb float64) []change {
	pts := s.points[key]
	i, j := idxAfter(pts, ta), idxAfter(pts, tb)
	var prev *float64
	if i > 0 {
		prev = pts[i-1].v
	}
	var out []change
	for _, p := range pts[i:j] {
		out = append(out, change{p.t, prev, p.v})
		prev = p.v
	}
	return out
}

func (s *metricSeries) errorsIn(ta, tb float64) []timedText {
	var out []timedText
	for _, e := range s.errors {
		if e.t >= ta && e.t <= tb {
			out = append(out, e)
		}
	}
	return out
}

// monotonic folds counter resets (engine or relay restart) into an ever-rising value.
type monotonic struct {
	base float64
	last *float64
}

func (m *monotonic) next(v *float64) *float64 {
	if v == nil {
		if m.last == nil {
			return nil
		}
		return ptr(m.base + *m.last)
	}
	if m.last != nil && *v < *m.last {
		m.base += *m.last
	}
	m.last = ptr(*v)
	return ptr(m.base + *v)
}
