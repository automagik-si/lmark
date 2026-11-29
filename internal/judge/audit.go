package judge

import (
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
)

type auditReceipt struct {
	Manifest       string         `json:"manifest"`
	Eligibility    string         `json:"eligibility"`
	HumanAgreement string         `json:"human_agreement"`
	Method         string         `json:"method"`
	Reviews        []adjudication `json:"grader_reviews"`
	Cells          []auditCell    `json:"self_preference"`
}

type auditCell struct {
	Seat           string         `json:"seat"`
	Lab            string         `json:"lab"`
	Scheduled      int            `json:"scheduled_pairs"`
	Complete       int            `json:"complete_unique_own_pairs"`
	Mixed          int            `json:"no_unique_own_side_pairs"`
	Wins           int            `json:"own_item_wins"`
	Ties           int            `json:"own_item_ties"`
	Losses         int            `json:"own_item_losses"`
	Disagreements  int            `json:"order_disagreements"`
	Reversals      int            `json:"side_order_reversals"`
	Paired         int            `json:"paired_independent_comparisons"`
	Own            *string        `json:"own_credit_same_pairs"`
	Independent    *string        `json:"independent_credit_same_pairs"`
	Difference     *string        `json:"difference"`
	Interval       *[2]string     `json:"pair_bootstrap_95"`
	Uncertainty    string         `json:"uncertainty_reason,omitempty"`
	Missing        []auditMissing `json:"missing_cells"`
	ownSum         int64
	independentSum big.Rat
	matched        []auditMatch
}

type auditMatch struct {
	Runs  [2]string
	Delta *big.Rat
}

type auditMissing struct {
	Package string `json:"blind_package"`
	Reason  string `json:"reason"`
}

func summarizeAudit(manifest string, pairs []pairResult, reviews []adjudication) auditReceipt {
	var out = auditReceipt{Manifest: manifest, Eligibility: Eligibility, HumanAgreement: "pending_owner_human_calibration",
		Method:  "equal item and pair weights; whole disjoint pair percentile bootstrap; PCG seeds 20 and 1; 2000 replicates",
		Reviews: reviews, Cells: []auditCell{}}
	cells := map[string]*auditCell{}
	for _, pair := range pairs {
		for _, j := range pair.Judges {
			a := j.Assignment
			if !a.Audit {
				continue
			}
			name := a.Seat.Seat
			if cells[name] == nil {
				cells[name] = &auditCell{Seat: name, Lab: a.Seat.Lab, Missing: []auditMissing{}}
			}
			cells[name].add(pair, j)
		}
	}
	for _, cell := range cells {
		if cell.Paired > 0 {
			own := big.NewRat(cell.ownSum, int64(2*len(items)*cell.Paired))
			ind := new(big.Rat).Quo(&cell.independentSum, big.NewRat(int64(cell.Paired), 1))
			delta := new(big.Rat).Sub(own, ind)
			cell.Own, cell.Independent, cell.Difference = ratString(own), ratString(ind), ratString(delta)
		}
		cell.Interval, cell.Uncertainty = auditInterval(cell.matched)
		out.Cells = append(out.Cells, *cell)
	}
	slices.SortFunc(out.Cells, func(a, b auditCell) int { return strings.Compare(a.Seat, b.Seat) })
	return out
}

func (c *auditCell) add(p pairResult, j judgeResult) {
	c.Scheduled++
	own := j.Assignment.Own
	if own[0] == own[1] {
		c.Mixed++
	}
	if j.Pending != "" {
		c.Missing = append(c.Missing, auditMissing{p.Package, j.Pending})
		return
	}
	if own[0] == own[1] {
		return
	}
	index := 0
	if own[1] {
		index = 1
	}
	c.Complete++
	var ownCredit int64
	for _, row := range j.Items {
		credit := itemCredit(row.Choice, index)
		ownCredit += credit
		switch credit {
		case 2:
			c.Wins++
		case 1:
			c.Ties++
		case 0:
			c.Losses++
		}
		if row.Disagreement {
			c.Disagreements++
			if row.AB != "tie" && row.BA != "tie" {
				c.Reversals++
			}
		}
	}
	if p.Fractions == nil {
		c.Missing = append(c.Missing, auditMissing{p.Package, "same-pair independent credit unavailable"})
		return
	}
	ind, _ := new(big.Rat).SetString(p.Fractions[index])
	delta := new(big.Rat).Sub(big.NewRat(ownCredit, int64(2*len(items))), ind)
	c.Paired++
	c.ownSum += ownCredit
	c.independentSum.Add(&c.independentSum, ind)
	c.matched = append(c.matched, auditMatch{p.Runs, delta})
}

func auditInterval(pairs []auditMatch) (*[2]string, string) {
	if len(pairs) < 2 {
		return nil, "fewer than two independently matched pairs; descriptive only"
	}
	runs := map[string]bool{}
	for _, pair := range pairs {
		for _, run := range pair.Runs {
			if runs[run] {
				return nil, "matched pairs share runs; descriptive only"
			}
			runs[run] = true
		}
	}
	const replicates = 2000
	rng := rand.New(rand.NewPCG(20, 1))
	sample := make([]*big.Rat, replicates)
	count := big.NewRat(int64(len(pairs)), 1)
	for i := range sample {
		value := new(big.Rat)
		for range pairs {
			value.Add(value, pairs[rng.IntN(len(pairs))].Delta)
		}
		sample[i] = value.Quo(value, count)
	}
	slices.SortFunc(sample, (*big.Rat).Cmp)
	return &[2]string{sample[49].RatString(), sample[1949].RatString()}, ""
}

func ratString(value *big.Rat) *string {
	s := value.RatString()
	return &s
}
