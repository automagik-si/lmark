package telemetry

import "math"

// Card energy (RFC-0006 section 5): trapezoid integral of nvidia-smi power.draw per card over [t0, t_end].

const EnergyScope = "GPU cards only: trapezoid integral of nvidia-smi power.draw per card over t0..t_end; " +
	"host CPU, memory, fans and PSU losses are not measured"

const (
	energyMaxGapS  = 10.0 // a larger gap between power samples makes the integral null
	energyMaxEdgeS = 3.0  // the samples must reach each end of the window within this
)

type wPoint struct{ t, w float64 }

func interp(p0, p1 wPoint, t float64) float64 {
	if p1.t == p0.t {
		return p0.w
	}
	return p0.w + (p1.w-p0.w)*(t-p0.t)/(p1.t-p0.t)
}

type energyInfo struct {
	Samples int     `json:"samples"`
	MaxGapS float64 `json:"max_gap_s"`
}

// integrate returns joules over [t0, tEnd], with the window edges interpolated between neighbouring samples
// (or held from the nearest sample when an edge lies outside them), or a reason why it cannot.
func integrate(points []wPoint, t0, tEnd float64) (*float64, energyInfo, string) {
	var info energyInfo
	if len(points) < 2 {
		return nil, info, "fewer than 2 power samples"
	}
	first, last := points[0], points[len(points)-1]
	if first.t-t0 > energyMaxEdgeS || tEnd-last.t > energyMaxEdgeS {
		return nil, info, sprintf("power samples cover %.1f..%.1f s of the window, not its ends", first.t-t0, last.t-t0)
	}
	var before, inside, after []wPoint
	for _, p := range points {
		switch {
		case p.t <= t0:
			before = append(before, p)
		case p.t >= tEnd:
			after = append(after, p)
		default:
			inside = append(inside, p)
		}
	}
	firstIn, lastIn := last, first
	if len(inside) > 0 {
		firstIn, lastIn = inside[0], inside[len(inside)-1]
	} else {
		if len(after) > 0 {
			firstIn = after[0]
		}
		if len(before) > 0 {
			lastIn = before[len(before)-1]
		}
	}
	w0, w1 := first.w, last.w
	if len(before) > 0 {
		w0 = interp(before[len(before)-1], firstIn, t0)
	}
	if len(after) > 0 {
		w1 = interp(lastIn, after[0], tEnd)
	}
	seq := append(append([]wPoint{{t0, w0}}, inside...), wPoint{tEnd, w1})
	j, gap := 0.0, 0.0
	for i := 0; i+1 < len(seq); i++ {
		dt := seq[i+1].t - seq[i].t
		j += dt * (seq[i].w + seq[i+1].w) / 2
		gap = math.Max(gap, dt)
	}
	info = energyInfo{len(inside), r3(gap)}
	if gap > energyMaxGapS {
		return nil, info, sprintf("a %.1f s gap in the power samples (more than %.0f s)", gap, energyMaxGapS)
	}
	return &j, info, ""
}

func powerPoints(samples []gpuSample) []wPoint {
	var out []wPoint
	for _, s := range samples {
		if s.powerW != nil {
			out = append(out, wPoint{s.t, *s.powerW})
		}
	}
	return out
}
