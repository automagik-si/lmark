package rating

import (
	"math"
	"slices"
	"sort"
)

const (
	z95          = 1.96
	ratingAnchor = 1000
	eloScale     = 400 / math.Ln10
)

type match struct {
	a, b    string
	tally   Tally
	loc, ui float64
}

func graphReason(ids []string, anchor string, matches []match) string {
	if _, found := slices.BinarySearch(ids, anchor); !found {
		return "arena anchor missing from registered roster"
	}
	if len(matches) == 0 {
		return "no counted comparisons"
	}
	undirected := make(map[string][]string)
	wins := make(map[string][]string)
	losses := make(map[string][]string)
	for _, m := range matches {
		undirected[m.a] = append(undirected[m.a], m.b)
		undirected[m.b] = append(undirected[m.b], m.a)
		half := m.tally.Ties > 0 || m.tally.BothBad > 0
		if m.tally.Wins > 0 || half {
			wins[m.a] = append(wins[m.a], m.b)
			losses[m.b] = append(losses[m.b], m.a)
		}
		if m.tally.Losses > 0 || half {
			wins[m.b] = append(wins[m.b], m.a)
			losses[m.a] = append(losses[m.a], m.b)
		}
	}
	if reachable(anchor, undirected) != len(ids) {
		return "observed comparison graph disconnected"
	}
	if reachable(anchor, wins) != len(ids) || reachable(anchor, losses) != len(ids) {
		return "outcome graph separated"
	}
	return ""
}

func reachable(anchor string, graph map[string][]string) int {
	queue := []string{anchor}
	seen := map[string]bool{anchor: true}
	for i := 0; i < len(queue); i++ {
		for _, next := range graph[queue[i]] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return len(queue)
}

type designRow struct {
	x                []float64
	wins, loss, half float64
}

func estimate(ids []string, anchor string, matches []match, controlled bool) (Fit, *Estimate, *Estimate) {
	out := Fit{Anchor: anchor, Pending: graphReason(ids, anchor, matches)}
	if out.Pending != "" {
		return out, nil, nil
	}
	free := make(map[string]int, len(ids)-1)
	for _, id := range ids {
		if id != anchor {
			free[id] = len(free)
		}
	}
	n := len(free)
	if controlled {
		n += 2
	}
	rows := make([]designRow, 0, len(matches))
	scales := make([]float64, n)
	for _, m := range matches {
		row := designRow{make([]float64, n), float64(m.tally.Wins), float64(m.tally.Losses), float64(m.tally.Ties + m.tally.BothBad)}
		if i, ok := free[m.a]; ok {
			row.x[i] = 1
		}
		if i, ok := free[m.b]; ok {
			row.x[i] = -1
		}
		if controlled {
			row.x[n-2], row.x[n-1] = m.loc, m.ui
		}
		for i, x := range row.x {
			scales[i] = max(scales[i], math.Abs(x))
		}
		rows = append(rows, row)
	}
	for i, scale := range scales {
		if scale == 0 {
			out.Pending = "rank-deficient design"
			return out, nil, nil
		}
		for _, r := range rows {
			r.x[i] /= scale
		}
	}

	theta := make([]float64, n)
	info, gradient, ll := information(rows, theta)
	factor := cholesky(info)
	if factor == nil {
		out.Pending = "rank-deficient design"
		return out, nil, nil
	}
	if controlled {
		if pending := separation(rows, n); pending != "" {
			out.Pending = pending
			return out, nil, nil
		}
	}
	for iter := 0; iter < 200; iter++ {
		step := solve(factor, gradient)
		if maxAbs(step) <= 1e-10 {
			se := sandwichSE(rows, theta, factor)
			return display(out, ids, free, theta, se, scales, controlled)
		}
		candidate := make([]float64, n)
		accepted := false
		for fraction := 1.0; fraction >= 1e-12; fraction /= 2 {
			for i, value := range theta {
				candidate[i] = value + fraction*step[i]
			}
			next := logLikelihood(rows, candidate)
			if finite(next) && next >= ll-1e-14*max(1, math.Abs(ll)) {
				accepted = true
				break
			}
		}
		if !accepted {
			break
		}
		theta = candidate
		info, gradient, ll = information(rows, theta)
		factor = cholesky(info)
		if factor == nil {
			out.Pending = "unusable information matrix during fit"
			return out, nil, nil
		}
	}
	out.Pending = "fit did not converge"
	return out, nil, nil
}

func dot(a, b []float64) float64 {
	value := 0.0
	for i, x := range a {
		value += x * b[i]
	}
	return value
}

func maxAbs(values []float64) float64 {
	m := 0.0
	for _, v := range values {
		m = max(m, math.Abs(v))
	}
	return m
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func probabilities(z float64) (p, q, logP, logQ float64) {
	t := math.Exp(-math.Abs(z))
	denom := 1 + t
	logDenom := math.Log1p(t)
	if z >= 0 {
		return 1 / denom, t / denom, -logDenom, -z - logDenom
	}
	return t / denom, 1 / denom, z - logDenom, -logDenom
}

func (r designRow) logLikelihood(logP, logQ float64) float64 {
	return (r.wins+0.5*r.half)*logP + (r.loss+0.5*r.half)*logQ
}

func logLikelihood(rows []designRow, theta []float64) float64 {
	ll := 0.0
	for _, r := range rows {
		_, _, logP, logQ := probabilities(dot(r.x, theta))
		ll += r.logLikelihood(logP, logQ)
	}
	return ll
}

func square(n int) [][]float64 {
	m := make([][]float64, n)
	for i := range m {
		m[i] = make([]float64, n)
	}
	return m
}

func information(rows []designRow, theta []float64) ([][]float64, []float64, float64) {
	h := square(len(theta))
	g := make([]float64, len(theta))
	ll := 0.0
	for _, r := range rows {
		p, q, logP, logQ := probabilities(dot(r.x, theta))
		delta := (r.wins+0.5*r.half)*q - (r.loss+0.5*r.half)*p
		weight := (r.wins + r.loss + r.half) * p * q
		ll += r.logLikelihood(logP, logQ)
		for i, x := range r.x {
			g[i] += x * delta
			for j, y := range r.x[:i+1] {
				h[i][j] += x * y * weight
			}
		}
	}
	return h, g, ll
}

// cholesky checks numerical rank relative to each column's information.
// The likelihood fits use the lower triangle throughout.
func cholesky(h [][]float64) [][]float64 {
	l := square(len(h))
	for i := range h {
		for j := 0; j <= i; j++ {
			v := h[i][j] - dot(l[i][:j], l[j][:j])
			if i == j {
				if !finite(v) || v <= 1e-12*h[i][i] {
					return nil
				}
				l[i][i] = math.Sqrt(v)
			} else {
				l[i][j] = v / l[j][j]
			}
		}
	}
	return l
}

func solve(l [][]float64, b []float64) []float64 {
	x := make([]float64, len(b))
	for i := range l {
		x[i] = (b[i] - dot(l[i][:i], x[:i])) / l[i][i]
	}
	for i := len(l) - 1; i >= 0; i-- {
		x[i] /= l[i][i]
		for j := 0; j < i; j++ {
			x[j] -= l[i][j] * x[i]
		}
	}
	return x
}

// sandwichSE accumulates the diagonal of H⁻¹ M H⁻¹ as a sum of squares.
// Every individual vote contributes its squared residual, even in an aggregate.
func sandwichSE(rows []designRow, theta []float64, factor [][]float64) []float64 {
	diag := make([]float64, len(theta))
	for _, r := range rows {
		p, q, _, _ := probabilities(dot(r.x, theta))
		halfResidual := 0.5 * (q - p)
		meat := r.wins*q*q + r.loss*p*p + r.half*halfResidual*halfResidual
		influence := solve(factor, r.x)
		for i, v := range influence {
			diag[i] += meat * v * v
		}
	}
	for i := range diag {
		diag[i] = math.Sqrt(diag[i])
	}
	return diag
}

func normal(value, se float64) Estimate {
	return Estimate{value, se, value - z95*se, value + z95*se}
}

func display(out Fit, ids []string, free map[string]int, theta, se, scales []float64, controlled bool) (Fit, *Estimate, *Estimate) {
	for i := range theta {
		theta[i] /= scales[i]
		se[i] /= scales[i]
		scale := 1.0
		if i < len(free) {
			scale = eloScale
		}
		if !finite(ratingAnchor + math.Abs(theta[i])*scale + z95*se[i]*scale) {
			out.Pending = "unusable estimates or sandwich covariance"
			return out, nil, nil
		}
	}
	for _, id := range ids {
		e := normal(ratingAnchor, 0)
		if i, ok := free[id]; ok {
			e = normal(ratingAnchor+eloScale*theta[i], eloScale*se[i])
		}
		out.Rows = append(out.Rows, Row{ID: id, Estimate: e})
	}
	rank(out.Rows)
	if controlled {
		i := len(free)
		loc, ui := normal(theta[i], se[i]), normal(theta[i+1], se[i+1])
		return out, &loc, &ui
	}
	return out, nil, nil
}

func rank(rows []Row) {
	for i, row := range rows {
		r := RankRange{1, len(rows)}
		for _, other := range rows {
			if other.Lower > row.Upper {
				r.Best++
			}
			if other.Upper < row.Lower {
				r.Worst--
			}
		}
		rows[i].Rank = r
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Value == rows[j].Value {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].Value > rows[j].Value
	})
}
