package repeats

import (
	"fmt"
	"math/big"
	"slices"
	"sort"
)

type Direction int

const (
	HigherIsBetter Direction = iota
	LowerIsBetter
)

type RankRange struct{ Best, Worst int }

type CohortRanks struct {
	Ranges                 map[string]RankRange
	DefinedDrawsBySystem   map[string]int
	JointDefined, JointAll *big.Int
	PendingSystems         []string
}

// RankCohort computes the 95% run-bootstrap rank range. Inputs are summaries
// from Summarize for the same registered metric and cohort. No joint product
// of resample values is materialized.
func RankCohort(cohort map[string]Summary, direction Direction) (CohortRanks, error) {
	if len(cohort) == 0 || (direction != HigherIsBetter && direction != LowerIsBetter) {
		return CohortRanks{}, fmt.Errorf("a nonempty cohort and a known metric direction are required")
	}
	out := CohortRanks{DefinedDrawsBySystem: make(map[string]int, len(cohort))}
	ids := make([]string, 0, len(cohort))
	for id := range cohort {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	prefixes := make(map[string][]int, len(cohort))
	defined := big.NewInt(1)
	for _, id := range ids {
		d := cohort[id].distribution
		if len(d) == 0 {
			out.PendingSystems = append(out.PendingSystems, id)
			continue
		}
		prefix := make([]int, len(d)+1)
		for i, m := range d {
			prefix[i+1] = prefix[i] + m.count
		}
		prefixes[id] = prefix
		n := prefix[len(d)]
		out.DefinedDrawsBySystem[id] = n
		defined.Mul(defined, big.NewInt(int64(n)))
	}
	if len(out.PendingSystems) > 0 {
		return out, nil
	}
	out.JointDefined = defined
	out.JointAll = new(big.Int).Exp(big.NewInt(Draws), big.NewInt(int64(len(cohort))), nil)
	out.Ranges = make(map[string]RankRange, len(cohort))
	for _, id := range ids {
		k := len(ids)
		best, worst := make([]big.Int, k), make([]big.Int, k)
		for _, candidate := range cohort[id].distribution {
			better, worse := []big.Int{*big.NewInt(1)}, []big.Int{*big.NewInt(1)}
			for _, other := range ids {
				if id == other {
					continue
				}
				d, prefix := cohort[other].distribution, prefixes[other]
				l := sort.Search(len(d), func(i int) bool { return d[i].value.Cmp(candidate.value) >= 0 })
				u := sort.Search(len(d), func(i int) bool { return d[i].value.Cmp(candidate.value) > 0 })
				low, high := prefix[l], prefix[len(d)]-prefix[u]
				if direction == LowerIsBetter {
					low, high = high, low
				}
				better = addOpponent(better, high, prefix[len(d)]-high)
				worse = addOpponent(worse, low, prefix[len(d)]-low)
			}
			weight := big.NewInt(int64(candidate.count))
			var term big.Int
			for i := range better {
				best[i].Add(&best[i], term.Mul(&better[i], weight))
				worst[k-1-i].Add(&worst[k-1-i], term.Mul(&worse[i], weight))
			}
		}
		out.Ranges[id] = RankRange{rankQuantile(best, defined, 1, false), rankQuantile(worst, defined, 39, true)}
	}
	return out, nil
}

// Add an independent opponent's counted outcomes to the distribution of how
// many opponents are strictly better (or strictly worse).
func addOpponent(previous []big.Int, strict, other int) []big.Int {
	next := make([]big.Int, len(previous)+1)
	s, o := big.NewInt(int64(strict)), big.NewInt(int64(other))
	var term big.Int
	for i := range previous {
		next[i].Add(&next[i], term.Mul(&previous[i], o))
		next[i+1].Add(&next[i+1], term.Mul(&previous[i], s))
	}
	return next
}

func rankQuantile(dist []big.Int, total *big.Int, numerator int64, ceil bool) int {
	lo, remainder := orderPosition(total, numerator)
	a := rankAt(dist, lo)
	if remainder == 0 {
		return a
	}
	b := rankAt(dist, lo.Add(lo, big.NewInt(1)))
	delta := int64(b-a) * remainder
	if ceil {
		delta += 39
	}
	return a + int(delta/40)
}

func rankAt(dist []big.Int, position *big.Int) int {
	var sum big.Int
	for i := range dist {
		sum.Add(&sum, &dist[i])
		if position.Cmp(&sum) < 0 {
			return i + 1
		}
	}
	panic("bootstrap rank position outside distribution")
}
