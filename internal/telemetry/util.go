package telemetry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Times inside the package are float64 epoch seconds on the build host's clock (the clock of t0 and t_end).

func epoch(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func fromEpoch(s float64) time.Time {
	sec, frac := math.Modf(s)
	return time.Unix(int64(sec), int64(math.Round(frac*1e9))).UTC()
}

// iso formats epoch seconds as RFC 3339 UTC with milliseconds; nil stays nil.
func iso(t *float64) *string {
	if t == nil {
		return nil
	}
	s := isoS(*t)
	return &s
}

func isoS(t float64) string {
	return fromEpoch(t).Format("2006-01-02T15:04:05.000Z")
}

// parseTimeRaw reads a JSON timestamp: an ISO 8601 string, "@epoch", epoch seconds or epoch milliseconds.
func parseTimeRaw(raw json.RawMessage) *float64 {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil
		}
		return parseTimeString(s)
	}
	v, err := strconv.ParseFloat(string(raw), 64)
	if err != nil {
		return nil
	}
	if v > 1e11 {
		v /= 1000
	}
	return &v
}

func parseTimeString(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "@") {
		v, err := strconv.ParseFloat(s[1:], 64)
		if err != nil {
			return nil
		}
		return &v
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		if v > 1e11 {
			v /= 1000
		}
		return &v
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			v := epoch(t)
			return &v
		}
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

func r3(v float64) float64 { return round(v, 3) }

func round(v float64, nd int) float64 {
	p := math.Pow(10, float64(nd))
	return math.Round(v*p) / p
}

func rptr(v *float64, nd int) *float64 {
	if v == nil {
		return nil
	}
	return ptr(round(*v, nd))
}

func iptr(v *float64) *int64 {
	if v == nil {
		return nil
	}
	return ptr(int64(math.Round(*v)))
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// ---- intervals: [a, b) pairs in epoch seconds

type interval struct{ a, b float64 }

// merge returns the sorted, non-overlapping union; empty and inverted intervals are dropped.
func merge(in []interval) []interval {
	var xs []interval
	for _, iv := range in {
		if iv.b > iv.a {
			xs = append(xs, iv)
		}
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].a < xs[j].a || (xs[i].a == xs[j].a && xs[i].b < xs[j].b) })
	var out []interval
	for _, iv := range xs {
		if n := len(out); n > 0 && iv.a <= out[n-1].b {
			if iv.b > out[n-1].b {
				out[n-1].b = iv.b
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}

func clip(in []interval, lo, hi float64) []interval {
	var out []interval
	for _, iv := range in {
		if iv.b > lo && iv.a < hi {
			out = append(out, interval{math.Max(iv.a, lo), math.Min(iv.b, hi)})
		}
	}
	return out
}

func length(in []interval) float64 {
	s := 0.0
	for _, iv := range in {
		s += iv.b - iv.a
	}
	return s
}

// subtract returns the parts of merged base not covered by merged minus.
func subtract(base, minus []interval) []interval {
	var out []interval
	j := 0
	for _, iv := range base {
		cur := iv.a
		for j < len(minus) && minus[j].b <= cur {
			j++
		}
		for k := j; k < len(minus) && minus[k].a < iv.b; k++ {
			if minus[k].a > cur {
				out = append(out, interval{cur, minus[k].a})
			}
			cur = math.Max(cur, minus[k].b)
		}
		if cur < iv.b {
			out = append(out, interval{cur, iv.b})
		}
	}
	return out
}

func percentile(vals []float64, q float64) *float64 {
	if len(vals) == 0 {
		return nil
	}
	xs := append([]float64(nil), vals...)
	sort.Float64s(xs)
	pos := q / 100 * float64(len(xs)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	v := xs[lo] + (xs[hi]-xs[lo])*(pos-float64(lo))
	return &v
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return trunc(err.Error(), 300)
}

func fmtF(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }
