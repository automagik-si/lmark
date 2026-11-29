package stability

import (
	"math"
	"math/big"
	"slices"

	"automagik.si/lmark/internal/verdict"
)

type Spread struct {
	N             int      `json:"n"`
	Mean          float64  `json:"mean_wall_s"`
	SampleSD      float64  `json:"sample_sd_s"`
	CV            float64  `json:"cv"`
	Min           float64  `json:"min_wall_s"`
	Max           float64  `json:"max_wall_s"`
	MaxOverMin    *float64 `json:"max_over_min"`
	MinOverMaxPct float64  `json:"min_over_max_pct"`
}

func measureSpread(times []*big.Rat) (*Spread, []verdict.Guard) {
	rational := func(n int) *big.Rat { return big.NewRat(int64(n), 1) }
	asFloat := func(r *big.Rat) float64 { f, _ := r.Float64(); return f }
	n := len(times)
	mean := new(big.Rat)
	for _, t := range times {
		mean.Add(mean, t)
	}
	mean.Quo(mean, rational(n))
	variance := new(big.Rat)
	for _, t := range times {
		d := new(big.Rat).Sub(t, mean)
		variance.Add(variance, d.Mul(d, d))
	}
	variance.Quo(variance, rational(n-1))

	// Guard comparisons use the exact decimal times from the sealed records.
	cvSquared := new(big.Rat).Quo(variance, new(big.Rat).Mul(mean, mean))
	minimum := slices.MinFunc(times, (*big.Rat).Cmp)
	maximum := slices.MaxFunc(times, (*big.Rat).Cmp)
	ratio := new(big.Rat).Quo(maximum, minimum)
	inversePct := new(big.Rat).Quo(new(big.Rat).Mul(minimum, rational(100)), maximum)
	sd := new(big.Float).SetRat(variance)
	sdf, _ := sd.Sqrt(sd).Float64()
	spread := &Spread{
		N: n, Mean: asFloat(mean), SampleSD: sdf, CV: math.Sqrt(asFloat(cvSquared)),
		Min: asFloat(minimum), Max: asFloat(maximum), MinOverMaxPct: asFloat(inversePct),
	}
	if f := asFloat(ratio); !math.IsInf(f, 0) {
		spread.MaxOverMin = &f
	}
	return spread, []verdict.Guard{
		verdict.Check("cv", cvSquared.Cmp(big.NewRat(1, 100)) <= 0, "sample CV exceeds 0.10"),
		verdict.Check("max_over_min", ratio.Cmp(big.NewRat(5, 4)) <= 0, "slowest-to-fastest wall-time ratio exceeds 1.25"),
	}
}
