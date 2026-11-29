package repeats

import (
	"fmt"
	"math/big"
	"sort"
)

const Draws = Slots * Slots * Slots * Slots * Slots

// Observation is a measurement on the corresponding counted slot (including
// measured zero), an established layer exclusion, or missing required data.
type Observation struct {
	Value              *big.Rat
	Exclusion, Missing string
}

type Interval struct {
	Lower, Upper *big.Rat
}

type Summary struct {
	Mean                  *big.Rat
	CI95                  *Interval
	Pending               string
	Eligible              int
	Exclusions, Missing   [Slots]string
	Method                string
	DrawCount, EmptyDraws int
	Seed                  int
	distribution          []mass
}

type mass struct {
	value *big.Rat
	count int
}

// Summarize enumerates the 5^5 equally weighted ordered draws by multiset.
// Undefined conditional draws are omitted from the type-7 quantiles.
func Summarize(observations [Slots]Observation) (Summary, error) {
	out := Summary{Method: "exact", DrawCount: Draws, Seed: 0}
	sum := new(big.Rat)
	for i, o := range observations {
		switch {
		case (o.Value != nil && (o.Exclusion != "" || o.Missing != "")) || (o.Exclusion != "" && o.Missing != ""):
			return Summary{}, fmt.Errorf("slot %d has conflicting metric evidence", i+1)
		case o.Value != nil:
			out.Eligible++
			sum.Add(sum, o.Value)
		case o.Exclusion != "":
			out.Exclusions[i] = o.Exclusion
		default:
			out.Missing[i] = o.Missing
			if out.Missing[i] == "" {
				out.Missing[i] = "required observation missing"
			}
			out.Pending = "required slot observation missing"
		}
	}
	if out.Pending != "" {
		return out, nil
	}
	if out.Eligible == 0 {
		out.Pending = "no admissible builds"
		out.EmptyDraws = Draws
		return out, nil
	}
	out.Mean = sum.Quo(sum, big.NewRat(int64(out.Eligible), 1))
	distribution, empty := meanDistribution(observations)
	out.distribution, out.EmptyDraws = distribution, empty
	out.CI95 = &Interval{quantile(distribution, Draws-empty, 1), quantile(distribution, Draws-empty, 39)}
	return out, nil
}

func meanDistribution(observations [Slots]Observation) ([]mass, int) {
	factorial := [Slots + 1]int{1, 1, 2, 6, 24, 120}
	var uses [Slots]int
	var dist []mass
	empty := 0
	var enumerate func(int, int)
	enumerate = func(depth, from int) {
		if depth < Slots {
			for i := from; i < Slots; i++ {
				uses[i]++
				enumerate(depth+1, i)
				uses[i]--
			}
			return
		}
		count, k := factorial[Slots], 0
		sum := new(big.Rat)
		for i, times := range uses {
			count /= factorial[times]
			if times > 0 && observations[i].Value != nil {
				sum.Add(sum, new(big.Rat).Mul(observations[i].Value, big.NewRat(int64(times), 1)))
				k += times
			}
		}
		if k == 0 {
			empty += count
			return
		}
		dist = append(dist, mass{sum.Quo(sum, big.NewRat(int64(k), 1)), count})
	}
	enumerate(0, 0)
	sort.Slice(dist, func(i, j int) bool { return dist[i].value.Cmp(dist[j].value) < 0 })
	merged := dist[:0]
	for _, m := range dist {
		if n := len(merged); n > 0 && merged[n-1].value.Cmp(m.value) == 0 {
			merged[n-1].count += m.count
		} else {
			merged = append(merged, m)
		}
	}
	return merged, empty
}

// The requested percentiles are 1/40 and 39/40. Keep the type-7 interpolation
// exact so a tied value or an integral rank stays exact at any cohort size.
func orderPosition(total *big.Int, numerator int64) (lo *big.Int, remainder int64) {
	pos := new(big.Int).Sub(total, big.NewInt(1))
	pos.Mul(pos, big.NewInt(numerator))
	remainderInt := new(big.Int)
	pos.QuoRem(pos, big.NewInt(40), remainderInt)
	return pos, remainderInt.Int64()
}

func quantile(dist []mass, total int, numerator int64) *big.Rat {
	lo, remainder := orderPosition(big.NewInt(int64(total)), numerator)
	a := orderValue(dist, int(lo.Int64()))
	if remainder == 0 {
		return new(big.Rat).Set(a)
	}
	b := orderValue(dist, int(lo.Int64())+1)
	delta := new(big.Rat).Sub(b, a)
	delta.Mul(delta, big.NewRat(remainder, 40))
	return delta.Add(delta, a)
}

func orderValue(dist []mass, position int) *big.Rat {
	for _, m := range dist {
		if position < m.count {
			return m.value
		}
		position -= m.count
	}
	panic("bootstrap order position outside distribution")
}
