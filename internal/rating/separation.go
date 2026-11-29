package rating

import "math"

// A separating direction has a nonnegative signed margin on every observed
// outcome and a positive margin on at least one. Half-wins and mixed pairs
// impose both signs. Test for such a direction before fitting the covariates.
func separation(rows []designRow, n int) string {
	// Write the direction as d+ - d-, with nonnegative parts bounded by 1.
	// All constraints start feasible at zero. Maximize the sum of signed
	// margins for one-sided rows, which is strictly positive iff separated.
	var constraints [][]float64
	objective := make([]float64, 2*n+1)
	for _, row := range rows {
		pos := row.wins > 0 || row.half > 0
		neg := row.loss > 0 || row.half > 0
		for _, sign := range []float64{1, -1} {
			if (sign == 1 && !pos) || (sign == -1 && !neg) {
				continue
			}
			c := make([]float64, 2*n+1)
			for j, x := range row.x {
				c[j], c[j+n] = -sign*x, sign*x
				if pos != neg {
					objective[j] += c[j]
					objective[j+n] += c[j+n]
				}
			}
			constraints = append(constraints, c)
		}
	}
	if maxAbs(objective) <= 1e-12 {
		return ""
	}
	for j := range 2 * n {
		c := make([]float64, 2*n+1)
		c[j], c[2*n] = 1, 1
		constraints = append(constraints, c)
	}
	optimum, ok := boundedMaximum(constraints, objective)
	switch {
	case !ok:
		return "controlled separation check did not converge"
	case optimum > 1e-9:
		return "controlled design separated"
	default:
		return ""
	}
}

// boundedMaximum runs primal simplex on an initially feasible tableau. The
// basis/nonbasis IDs implement Bland's rule for degenerate zero-bound rows.
func boundedMaximum(constraints [][]float64, objective []float64) (float64, bool) {
	const eps = 1e-12
	n := len(objective) - 1
	basis := make([]int, len(constraints))
	nonbasis := make([]int, n)
	for i := range basis {
		basis[i] = n + i
	}
	for j := range nonbasis {
		nonbasis[j] = j
	}
	tableau := append(constraints, objective)
	for iter := 0; iter < 10000; iter++ {
		col := -1
		for j, id := range nonbasis {
			if objective[j] < -eps && (col < 0 || id < nonbasis[col]) {
				col = j
			}
		}
		if col < 0 {
			return objective[n], finite(objective[n])
		}
		pivot := -1
		minRatio := math.Inf(1)
		for i, row := range constraints {
			if row[col] <= eps {
				continue
			}
			ratio := row[n] / row[col]
			if pivot < 0 || ratio < minRatio-eps || (math.Abs(ratio-minRatio) <= eps && basis[i] < basis[pivot]) {
				pivot, minRatio = i, ratio
			}
		}
		if pivot < 0 {
			return 0, false
		}
		row := tableau[pivot]
		scale := row[col]
		for j := range row {
			row[j] /= scale
		}
		row[col] = 1 / scale
		for i, other := range tableau {
			if i == pivot {
				continue
			}
			old := other[col]
			for j := range other {
				other[j] -= old * row[j]
			}
			other[col] = -old / scale
		}
		basis[pivot], nonbasis[col] = nonbasis[col], basis[pivot]
	}
	return 0, false
}
