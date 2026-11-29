// Package rating computes arena ratings from a single frozen, counted arena cut.
package rating

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
)

type Outcome string

const (
	AWin    Outcome = "A"
	BWin    Outcome = "B"
	Tie     Outcome = "tie"
	BothBad Outcome = "both_bad"
)

type Tier string

const (
	Validated Tier = "validated"
	Public    Tier = "public-passkey"
)

// Build identifies a registered run. A nil count is a missing measurement.
type Build struct {
	Run, System string
	LOC, UI     *int
}

// Ballot is an ordinary, finalized and eligible vote supplied by the private
// ledger, after its session quality, timing and withdrawal checks.
type Ballot struct {
	A, B, Voter string
	Outcome     Outcome
}

// Tally is relative to the first side of a pair, or to the row's own entrant.
type Tally struct {
	Wins, Losses, Ties, BothBad int
}

func (t Tally) Total() int { return t.Wins + t.Losses + t.Ties + t.BothBad }

func (t *Tally) add(a Tally) {
	t.Wins += a.Wins
	t.Losses += a.Losses
	t.Ties += a.Ties
	t.BothBad += a.BothBad
}

func (t Tally) reversed() Tally { return Tally{t.Losses, t.Wins, t.Ties, t.BothBad} }

type Pair struct {
	A, B string // canonical run IDs, A < B
	Tally
}

// Receipt is the non-identifying input to a numerical refit. DistinctVoters
// comes from the same private ledger and counts distinct people per system.
type Receipt struct {
	Pairs          []Pair
	DistinctVoters map[string]int
}

type Roster struct {
	Systems                 []string // predeclared, including systems with zero votes
	Builds                  []Build
	SystemAnchor, RunAnchor string
}

func (r Roster) index() ([]string, []string, map[string]Build, error) {
	systems := slices.Clone(r.Systems)
	slices.Sort(systems)
	for i, id := range systems {
		if id == "" || (i > 0 && id == systems[i-1]) {
			return nil, nil, nil, fmt.Errorf("empty or duplicate system ID %q", id)
		}
	}
	builds := make(map[string]Build, len(r.Builds))
	runs := make([]string, 0, len(r.Builds))
	for _, b := range r.Builds {
		if _, exists := builds[b.Run]; b.Run == "" || exists {
			return nil, nil, nil, fmt.Errorf("empty or duplicate run ID %q", b.Run)
		}
		if _, found := slices.BinarySearch(systems, b.System); !found {
			return nil, nil, nil, fmt.Errorf("run %q has unregistered system %q", b.Run, b.System)
		}
		if (b.LOC != nil && *b.LOC < 0) || (b.UI != nil && *b.UI < 0) {
			return nil, nil, nil, fmt.Errorf("run %q has a negative covariate count", b.Run)
		}
		builds[b.Run] = b
		runs = append(runs, b.Run)
	}
	slices.Sort(runs)
	return systems, runs, builds, nil
}

// Aggregate canonically orients ballots and removes person keys from the refit
// input. A repeated person/run pair is a ledger error.
func Aggregate(r Roster, ballots []Ballot) (Receipt, error) {
	_, _, builds, err := r.index()
	if err != nil {
		return Receipt{}, err
	}
	counts := make(map[[2]string]Tally)
	distinct := make(map[string]map[string]bool)
	seen := make(map[[3]string]bool)
	for _, v := range ballots {
		a, b := v.A, v.B
		left, lOK := builds[a]
		right, rOK := builds[b]
		if !lOK || !rOK || left.System == right.System || v.Voter == "" {
			return Receipt{}, fmt.Errorf("ineligible counted pair %q, %q or missing private voter key", a, b)
		}
		var t Tally
		switch v.Outcome {
		case AWin:
			t.Wins = 1
		case BWin:
			t.Losses = 1
		case Tie:
			t.Ties = 1
		case BothBad:
			t.BothBad = 1
		default:
			return Receipt{}, fmt.Errorf("unknown ballot outcome %q", v.Outcome)
		}
		if a > b {
			a, b, t = b, a, t.reversed()
		}
		key := [3]string{a, b, v.Voter}
		if seen[key] {
			return Receipt{}, fmt.Errorf("duplicate counted vote for pair %q, %q", a, b)
		}
		seen[key] = true
		for _, id := range []string{left.System, right.System} {
			if distinct[id] == nil {
				distinct[id] = make(map[string]bool)
			}
			distinct[id][v.Voter] = true
		}
		pair := [2]string{a, b}
		sum := counts[pair]
		sum.add(t)
		counts[pair] = sum
	}
	result := Receipt{DistinctVoters: make(map[string]int, len(distinct))}
	for id, voters := range distinct {
		result.DistinctVoters[id] = len(voters)
	}
	for pair, tally := range counts {
		result.Pairs = append(result.Pairs, Pair{pair[0], pair[1], tally})
	}
	sortPairs(result.Pairs)
	return result, nil
}

func sortPairs(pairs []Pair) {
	sort.Slice(pairs, func(i, j int) bool {
		a, b := pairs[i], pairs[j]
		if a.A == b.A {
			return a.B < b.B
		}
		return a.A < b.A
	})
}

type Estimate struct {
	Value, SE, Lower, Upper float64
}

type RankRange struct{ Best, Worst int }

type Row struct {
	ID string
	Estimate
	Rank RankRange
}

type Fit struct {
	Anchor  string
	Pending string
	Rows    []Row // point estimate descending, then stable ID
}

type Board struct {
	Counts map[string]Tally
	Fit
}

type Controlled struct {
	Fit
	LOC, UI                  *Estimate // log-odds coefficients
	BallotedBuilds, Measured int
	MissingLOC, MissingUI    []string // IDs of balloted builds, in stable order
}

type CutPolicy struct {
	Tier                       Tier
	EligiblePool, AtClosingCut bool // private eligibility and predeclared-cut receipts
	Exclusions                 map[string]int
}

type Sufficiency struct {
	Passed                    bool
	Failed                    []string
	MinComparisons, MinVoters int
	LargestHalfWidth          *float64
	Exclusions                map[string]int
}

type Result struct {
	Totals        Tally // canonical A wins, B wins, ties and both bad
	Systems, Runs Board
	Controlled    Controlled
	Sufficiency   Sufficiency // decision 5 for the raw system fit
}

// Evaluate refits a dated cut from its retained aggregates. The caller owns
// cutoff selection, roster eligibility, snapshot metadata and storage.
func Evaluate(r Roster, receipt Receipt, policy CutPolicy) (Result, error) {
	systems, runs, builds, err := r.index()
	if err != nil {
		return Result{}, err
	}
	pairs := slices.Clone(receipt.Pairs)
	sortPairs(pairs)
	result := Result{
		Systems: Board{Counts: emptyCounts(systems)},
		Runs:    Board{Counts: emptyCounts(runs)},
	}
	balloted := make(map[string]bool)
	total := 0
	for i, p := range pairs {
		a, aOK := builds[p.A]
		b, bOK := builds[p.B]
		if !aOK || !bOK || p.A >= p.B || a.System == b.System ||
			(i > 0 && p.A == pairs[i-1].A && p.B == pairs[i-1].B) {
			return Result{}, fmt.Errorf("invalid canonical pair %q, %q", p.A, p.B)
		}
		previous := total
		for _, n := range []int{p.Wins, p.Losses, p.Ties, p.BothBad} {
			if n < 0 || n > math.MaxInt-total {
				return Result{}, fmt.Errorf("invalid count for pair %q, %q", p.A, p.B)
			}
			total += n
		}
		if previous == total {
			return Result{}, fmt.Errorf("empty count for pair %q, %q", p.A, p.B)
		}
		result.Totals.add(p.Tally)
		addCount(result.Systems.Counts, a.System, p.Tally)
		addCount(result.Systems.Counts, b.System, p.Tally.reversed())
		addCount(result.Runs.Counts, p.A, p.Tally)
		addCount(result.Runs.Counts, p.B, p.Tally.reversed())
		balloted[p.A], balloted[p.B] = true, true
	}
	for id, n := range receipt.DistinctVoters {
		count, registered := result.Systems.Counts[id]
		if !registered || n < 0 || n > count.Total() {
			return Result{}, fmt.Errorf("invalid distinct voter count for system %q", id)
		}
	}
	systemMatches, runMatches := make([]match, 0, len(pairs)), make([]match, 0, len(pairs))
	for _, p := range pairs {
		systemMatches = append(systemMatches, match{a: builds[p.A].System, b: builds[p.B].System, tally: p.Tally})
		runMatches = append(runMatches, match{a: p.A, b: p.B, tally: p.Tally})
	}
	result.Systems.Fit, _, _ = estimate(systems, r.SystemAnchor, systemMatches, false)
	result.Runs.Fit, _, _ = estimate(runs, r.RunAnchor, runMatches, false)
	result.Controlled = control(systems, runs, builds, balloted, r.SystemAnchor, systemMatches, pairs)
	result.Sufficiency = checkSufficiency(result.Systems, receipt.DistinctVoters, policy)
	return result, nil
}

func emptyCounts(ids []string) map[string]Tally {
	m := make(map[string]Tally, len(ids))
	for _, id := range ids {
		m[id] = Tally{}
	}
	return m
}

func addCount(counts map[string]Tally, id string, tally Tally) {
	t := counts[id]
	t.add(tally)
	counts[id] = t
}

func control(systems, runs []string, builds map[string]Build, balloted map[string]bool, anchor string, matches []match, pairs []Pair) Controlled {
	out := Controlled{Fit: Fit{Anchor: anchor}, BallotedBuilds: len(balloted)}
	for _, id := range runs {
		if !balloted[id] {
			continue
		}
		b := builds[id]
		if b.LOC == nil {
			out.MissingLOC = append(out.MissingLOC, id)
		}
		if b.UI == nil {
			out.MissingUI = append(out.MissingUI, id)
		}
		if b.LOC != nil && b.UI != nil {
			out.Measured++
		}
	}
	if out.Measured != out.BallotedBuilds {
		out.Pending = "missing build covariates"
		return out
	}
	for i, p := range pairs {
		a, b := builds[p.A], builds[p.B]
		matches[i].loc = math.Log1p(float64(*a.LOC)) - math.Log1p(float64(*b.LOC))
		matches[i].ui = math.Log1p(float64(*a.UI)) - math.Log1p(float64(*b.UI))
	}
	out.Fit, out.LOC, out.UI = estimate(systems, anchor, matches, true)
	return out
}

func checkSufficiency(board Board, voters map[string]int, policy CutPolicy) Sufficiency {
	out := Sufficiency{Exclusions: maps.Clone(policy.Exclusions)}
	first := true
	for id, tally := range board.Counts {
		if first {
			out.MinComparisons, out.MinVoters = tally.Total(), voters[id]
			first = false
		}
		out.MinComparisons = min(out.MinComparisons, tally.Total())
		out.MinVoters = min(out.MinVoters, voters[id])
	}
	if policy.Tier != Validated || !policy.EligiblePool {
		out.Failed = append(out.Failed, "eligible validated pool required")
	}
	if !policy.AtClosingCut {
		out.Failed = append(out.Failed, "predeclared closing cut required")
	}
	if out.MinVoters < 20 {
		out.Failed = append(out.Failed, "fewer than 20 distinct counted voters for a system")
	}
	if out.MinComparisons < 200 {
		out.Failed = append(out.Failed, "fewer than 200 counted comparisons for a system")
	}
	if board.Pending != "" {
		out.Failed = append(out.Failed, board.Pending)
	} else {
		largest, widthsPass := 0.0, true
		for _, row := range board.Rows {
			if row.ID == board.Anchor {
				continue
			}
			half := z95 * row.SE
			largest = max(largest, half)
			widthsPass = widthsPass && half > 0 && half <= 100 && finite(half)
		}
		out.LargestHalfWidth = &largest
		if !widthsPass {
			out.Failed = append(out.Failed, "free system half-width outside (0, 100]")
		}
	}
	out.Passed = len(out.Failed) == 0
	return out
}
