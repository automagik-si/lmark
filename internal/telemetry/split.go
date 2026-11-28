package telemetry

import "math"

// Wall-time split, classifier version "1" (RFC-0006 section 2).
//
// [t0, t_end] is cut into 100 ms ticks; the last tick is shorter, so the ticks sum to wall_s exactly. Each tick
// takes the class active at its centre, in priority order decode > prefill > tool > idle:
//   - decode: a request of this run is between its first token and its end;
//   - prefill: a request of this run is between its start and its first token (engine queue time and prompt
//     rendering count as prefill: the request waits on the engine);
//   - tool: a tool call is open in session.jsonl (tool_execution_start to its toolResult);
//   - idle: none of these.
// Centre sampling moves each class boundary by at most half a tick. busy_s is, per class, the wall time with at
// least one interval of that class open, ignoring priority (subagents can overlap). exactSplit computes the same
// prioritised split without ticks, as the check of the tick resolution.

const (
	SplitVersion = "1"
	TickS        = 0.1
)

var splitClasses = []string{"decode", "prefill", "tool"}

type phaseReq struct{ start, firstToken, end *float64 }

// intervalsFromRequests: a request with no first token is prefill until its end; one with no end runs to t_end.
func intervalsFromRequests(reqs []phaseReq, tEnd float64) map[string][]interval {
	out := map[string][]interval{}
	for _, r := range reqs {
		if r.start == nil {
			continue
		}
		a := *r.start
		e := tEnd
		if r.end != nil {
			e = *r.end
		}
		if r.firstToken == nil || *r.firstToken > e {
			out["prefill"] = append(out["prefill"], interval{a, e})
			continue
		}
		ft := *r.firstToken
		out["prefill"] = append(out["prefill"], interval{a, math.Max(a, ft)})
		out["decode"] = append(out["decode"], interval{ft, e})
	}
	return out
}

// classify returns the prioritised tick totals (prefill, decode, tool, idle) and busy totals per class.
func classify(t0, tEnd float64, ivs map[string][]interval, tick float64) (map[string]float64, map[string]float64) {
	totals, busy, _ := classifyB(t0, tEnd, ivs, tick)
	return totals, busy
}

// classifyB is classify plus, per class, the number of class changes the class takes part in: each moves that
// class's tick total by at most half a tick from the exact split.
func classifyB(t0, tEnd float64, ivs map[string][]interval, tick float64) (map[string]float64, map[string]float64, map[string]int) {
	totals := map[string]float64{"decode": 0, "prefill": 0, "tool": 0, "idle": 0}
	bounds := map[string]int{}
	busy := map[string]float64{}
	merged := map[string][]interval{}
	for _, c := range splitClasses {
		merged[c] = merge(clip(ivs[c], t0, tEnd))
		busy[c] = length(merged[c])
	}
	wall := tEnd - t0
	if wall <= 0 {
		return totals, busy, bounds
	}
	n := int(math.Max(1, math.Ceil(wall/tick-1e-9)))
	ptrs := map[string]int{}
	prev := ""
	for i := 0; i < n; i++ {
		// durations from offsets, not from absolute epoch floats: at 1.8e9 s each subtraction loses ~0.2 µs
		d := tick
		if i == n-1 {
			d = wall - float64(n-1)*tick
		}
		mid := t0 + float64(i)*tick + d/2
		cls := "idle"
		for _, c := range splitClasses {
			iv := merged[c]
			k := ptrs[c]
			for k < len(iv) && iv[k].b <= mid {
				k++
			}
			ptrs[c] = k
			if k < len(iv) && iv[k].a <= mid {
				cls = c
				break
			}
		}
		totals[cls] += d
		if prev != "" && cls != prev {
			bounds[cls]++
			bounds[prev]++
		}
		prev = cls
	}
	return totals, busy, bounds
}

func exactSplit(t0, tEnd float64, ivs map[string][]interval) map[string]float64 {
	m := map[string][]interval{}
	for _, c := range splitClasses {
		m[c] = merge(clip(ivs[c], t0, tEnd))
	}
	pre := subtract(m["prefill"], m["decode"])
	higher := merge(append(append([]interval(nil), m["decode"]...), m["prefill"]...))
	tool := subtract(m["tool"], higher)
	out := map[string]float64{"decode": length(m["decode"]), "prefill": length(pre), "tool": length(tool)}
	out["idle"] = math.Max(0, tEnd-t0-out["decode"]-out["prefill"]-out["tool"])
	return out
}

// intervalsFromCounters is the engine-counter fallback at 1 s resolution: per scrape interval, decode when the
// generation counter rose, else prefill when the prompt counter rose or a request was running. This build counts
// prompt tokens only at a request's first output token, so prefill shows mostly as "a request was running".
func intervalsFromCounters(s *metricSeries, t0, tEnd float64) map[string][]interval {
	out := map[string][]interval{}
	samples := s.samplesIn(t0-2, tEnd+2)
	for i := 0; i+1 < len(samples); i++ {
		a, b := samples[i], samples[i+1]
		g := s.increase(kGen, a, b)
		p := s.increase(kPrompt, a, b)
		run := s.value(kRunning, b)
		if run == nil || *run == 0 {
			run = s.value(kRunning, a)
		}
		switch {
		case g != nil && *g > 0:
			out["decode"] = append(out["decode"], interval{a, b})
		case (p != nil && *p > 0) || (run != nil && *run > 0):
			out["prefill"] = append(out["prefill"], interval{a, b})
		}
	}
	return out
}
