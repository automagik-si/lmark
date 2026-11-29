package judge

import (
	"math/big"
	"slices"
	"strings"

	"automagik.si/lmark/internal/score"
)

const (
	layerGroup    = "judge/layers"
	snapshotGroup = "judge/snapshots"
)

type combinedItem struct {
	Item         string `json:"item"`
	AB           string `json:"ab"`
	BA           string `json:"ba_normalized"`
	Choice       string `json:"combined"`
	Disagreement bool   `json:"order_disagreement"`
}

type judgeResult struct {
	Assignment assignment          `json:"assignment"`
	Orders     map[string][]string `json:"attempts_by_order"`
	Reasons    map[string]string   `json:"pending_orders,omitempty"`
	Items      []combinedItem      `json:"combined_items"`
	Pending    string              `json:"pending_reason,omitempty"`
}

type pairResult struct {
	PairPlan
	Judges        []judgeResult `json:"judges"`
	Fractions     *[2]string    `json:"fractions"`
	Scheduled     int           `json:"independent_judges_scheduled"`
	Complete      int           `json:"independent_judges_complete"`
	Ties          int           `json:"genuine_ties"`
	Disagreements int           `json:"order_disagreements"`
	Pending       []string      `json:"pending_reasons"`
}

type opponent struct {
	Run      string   `json:"run_id"`
	Package  string   `json:"blind_package"`
	Fraction *string  `json:"pair_fraction"`
	Pending  []string `json:"pending_reasons"`
}

type mapping struct {
	Reference string   `json:"rehearsal_anchor,omitempty"`
	Slate     []string `json:"shared_opponent_slate"`
	Candidate *string  `json:"candidate_j"`
	Anchor    *string  `json:"anchor_j"`
	Bounded   *string  `json:"bounded_unrounded"`
	Pending   string   `json:"pending_reason,omitempty"`
}

type layer struct {
	Version       string     `json:"version"`
	Eligibility   string     `json:"eligibility"`
	Manifest      string     `json:"manifest"`
	Panel         string     `json:"panel_sha256"`
	View          string     `json:"view"`
	Task          string     `json:"task"`
	TaskVersion   string     `json:"task_version,omitempty"`
	Run           string     `json:"run_id"`
	Revision      string     `json:"sealed_revision,omitempty"`
	ScoreSnapshot string     `json:"original_score_snapshot,omitempty"`
	Audit         string     `json:"audit_receipt"`
	Opponents     []opponent `json:"opponents"`
	Complete      int        `json:"comparisons_complete"`
	Ties          int        `json:"genuine_ties"`
	Disagreements int        `json:"order_disagreements"`
	Mean          *string    `json:"j"`
	Status        string     `json:"status"`
	Calibration   string     `json:"calibration_status"`
	Mapping       mapping    `json:"rfc0031_mapping"`
}

type snapshot struct {
	Version     string            `json:"version"`
	Eligibility string            `json:"eligibility"`
	Manifest    string            `json:"manifest"`
	Pairs       []pairResult      `json:"pairs"`
	Layers      map[string]string `json:"run_layers"`
	Audit       string            `json:"audit_receipt"`
	Ledger      string            `json:"cost_ledger"`
	Pending     bool              `json:"pending"`
}

type costLedger struct {
	Manifest        string    `json:"manifest"`
	Label           string    `json:"eligibility"`
	Unit            string    `json:"unit"`
	Allowance       Allowance `json:"simulated_allowance"`
	Spent           Allowance `json:"known_simulated_spend"`
	Unknown         int       `json:"unknown_billing_attempts"`
	ReservedUnknown Allowance `json:"unreconciled_reservations"`
	Attempts        []attempt `json:"attempts"`
}

func publish(l *ledger, m manifest, decisions []adjudication) (string, bool, error) {
	out := snapshot{Version: Version, Eligibility: Eligibility, Manifest: l.manifest, Layers: map[string]string{}}
	runs := map[string]*layer{}
	for _, pair := range m.Pairs {
		p := evaluatePair(l, m.Plan.Allowance, pair, decisions)
		out.Pairs = append(out.Pairs, p)
		out.Pending = out.Pending || p.Fractions == nil
		for i, run := range p.Runs {
			if runs[run] == nil {
				runs[run] = &layer{Version: Version, Eligibility: Eligibility, Manifest: l.manifest, Panel: m.Panel, View: m.View,
					Task: m.Task, Run: run, ScoreSnapshot: m.Plan.Scores[run], Calibration: m.Calibration}
			}
			row := runs[run]
			if pair.Sides[i].Revision != "" {
				row.Revision, row.TaskVersion = pair.Sides[i].Revision, pair.TaskVersion
			}
			opp := opponent{Run: p.Runs[1-i], Package: p.Package, Pending: p.Pending}
			if p.Fractions != nil {
				opp.Fraction = &p.Fractions[i]
				row.Complete++
			}
			row.Opponents = append(row.Opponents, opp)
			row.Ties += p.Ties
			row.Disagreements += p.Disagreements
		}
	}
	var err error
	out.Audit, err = l.store.Put("judge/audits", summarizeAudit(l.manifest, out.Pairs, decisions))
	if err != nil {
		return "", false, err
	}
	cost := costLedger{Manifest: l.manifest, Label: Eligibility, Unit: "synthetic UTF-8 byte tokens and nano-USD, separate from builds",
		Allowance: m.Plan.Allowance, Spent: l.spent, Unknown: l.unknown, Attempts: l.records()}
	for _, a := range cost.Attempts {
		if a.cost() == nil {
			cost.ReservedUnknown.NanoUSD += a.Start.Reserve.NanoUSD
			cost.ReservedUnknown.Tokens += a.Start.Reserve.Tokens
		}
	}
	out.Ledger, err = l.store.Put("judge/cost-ledgers", cost)
	if err != nil {
		return "", false, err
	}
	for _, row := range runs {
		row.Audit = out.Audit
		slices.SortFunc(row.Opponents, func(a, b opponent) int { return strings.Compare(a.Run, b.Run) })
		row.Mean = mean(row)
		row.Status = "pending"
		if row.Mean != nil {
			row.Status = "complete"
		}
		for _, review := range decisions {
			if review.Run == row.Run && review.Disposition == "confirmed_instruction" {
				row.Status = "ineligible"
				break
			}
		}
	}
	for _, row := range runs {
		row.Mapping = mapLayer(row, runs[m.Plan.Anchor])
		id, err := l.store.Put(layerGroup, row)
		if err != nil {
			return "", false, err
		}
		out.Layers[row.Run] = id
	}
	id, err := l.store.Put(snapshotGroup, out)
	return id, out.Pending, err
}

func evaluatePair(l *ledger, limit Allowance, pair frozenPair, decisions []adjudication) pairResult {
	p := pairResult{PairPlan: pair.PairPlan, Judges: []judgeResult{}, Pending: []string{}}
	for _, reason := range []string{pair.Unavailable, pair.IndependentPending, l.handoff[pair.Package]} {
		if reason != "" {
			p.Pending = append(p.Pending, reason)
		}
	}
	hold := ""
	if run := confirmedRun(pair, decisions); run != "" {
		hold = "confirmed contestant grader instruction: " + run
	} else if hasUnresolved(l, pair, decisions) {
		hold = "grader allegation pending verifier review"
	}
	if hold != "" {
		p.Pending = append(p.Pending, hold)
	}
	var twiceCredit int64
	for _, a := range pair.Assignments {
		j := evaluateJudge(l, limit, pair, a, hold)
		p.Judges = append(p.Judges, j)
		if a.Audit {
			continue
		}
		p.Scheduled++
		if j.Pending != "" {
			p.Pending = append(p.Pending, a.Seat.Seat+": "+j.Pending)
			continue
		}
		p.Complete++
		for _, item := range j.Items {
			twiceCredit += itemCredit(item.Choice, 0)
			if item.Disagreement {
				p.Disagreements++
			} else if item.Choice == "tie" {
				p.Ties++
			}
		}
	}
	if len(p.Pending) == 0 && p.Scheduled != 0 && p.Complete == p.Scheduled {
		denominator := int64(2 * len(items) * p.Scheduled)
		p.Fractions = &[2]string{big.NewRat(twiceCredit, denominator).RatString(), big.NewRat(denominator-twiceCredit, denominator).RatString()}
	}
	return p
}

func evaluateJudge(l *ledger, limit Allowance, pair frozenPair, a assignment, hold string) judgeResult {
	j := judgeResult{Assignment: a, Orders: map[string][]string{}, Reasons: map[string]string{}, Items: []combinedItem{}, Pending: hold}
	var choices [2]map[string]string
	for i, order := range orders {
		j.Orders[order] = []string{}
		var last attempt
		for _, entry := range l.byPair[pair.Package] {
			if entry.Start.Assignment.Seat.Seat == a.Seat.Seat && entry.Start.Order == order {
				j.Orders[order] = append(j.Orders[order], entry.ID)
				last = entry
			}
		}
		switch {
		case last.End != nil && last.End.Parsed != nil && last.End.Failure == "" && last.cost() != nil:
			choices[i] = map[string]string{}
			for _, item := range last.End.Parsed.Items {
				choices[i][item.ID] = item.Choice
			}
		case hold != "":
			j.Reasons[order] = hold
		case last.ID != "" && last.cost() == nil:
			j.Reasons[order] = "unknown billing requires reconciliation"
		case last.End != nil && (!last.retryable() || last.Start.Number == 2):
			j.Reasons[order] = last.End.Failure
			if last.End.Transient && last.Start.Number == 2 {
				j.Reasons[order] = "same-pin retry exhausted: " + j.Reasons[order]
			}
		default:
			spec := callSpec(l.manifest, pair, a, order, 1, "")
			j.Reasons[order] = l.canCall(limit, spec)
			if j.Reasons[order] == "" {
				j.Reasons[order] = "scheduled order has no checked verdict"
			}
		}
	}
	if len(j.Reasons) != 0 {
		j.Pending = "waiting for checked verdicts in both orders"
	}
	for _, id := range items {
		row := combine(id, choices[0][id], choices[1][id])
		if row.Choice == "unverified" && j.Pending == "" {
			j.Pending = "required rubric item unverified"
		}
		j.Items = append(j.Items, row)
	}
	return j
}

func combine(item, ab, ba string) combinedItem {
	switch ba {
	case "A":
		ba = "B"
	case "B":
		ba = "A"
	}
	row := combinedItem{Item: item, AB: ab, BA: ba, Choice: "unverified"}
	switch {
	case ab == "" || ba == "" || ab == "unverified" || ba == "unverified":
	case ab == ba:
		row.Choice = ab
	default:
		row.Choice, row.Disagreement = "tie", true
	}
	return row
}

func itemCredit(choice string, side int) int64 {
	if choice == "tie" {
		return 1
	}
	if choice == "A" && side == 0 || choice == "B" && side == 1 {
		return 2
	}
	return 0
}

func mean(row *layer) *string {
	if row.Complete == 0 || row.Complete != len(row.Opponents) {
		return nil
	}
	total := new(big.Rat)
	for _, p := range row.Opponents {
		value, ok := new(big.Rat).SetString(*p.Fraction)
		if !ok {
			panic("invalid internal pair fraction")
		}
		total.Add(total, value)
	}
	value := total.Quo(total, big.NewRat(int64(row.Complete), 1)).RatString()
	return &value
}

func mapLayer(row, anchor *layer) mapping {
	out := mapping{Candidate: row.Mean, Slate: []string{}}
	if anchor == nil {
		out.Pending = "rehearsal anchor unavailable"
		return out
	}
	out.Reference, out.Anchor = anchor.Run, anchor.Mean
	for _, p := range row.Opponents {
		out.Slate = append(out.Slate, p.Run)
	}
	refSlate := make([]string, 0, len(anchor.Opponents))
	for _, p := range anchor.Opponents {
		refSlate = append(refSlate, p.Run)
	}
	switch {
	case !slices.Equal(out.Slate, refSlate) || slices.Contains(out.Slate, row.Run) || slices.Contains(out.Slate, anchor.Run):
		out.Pending = "candidate and anchor require the same disjoint opponent slate"
	case row.Mean == nil || anchor.Mean == nil:
		out.Pending = "complete candidate and anchor schedules required"
	default:
		candidate, _ := new(big.Rat).SetString(*row.Mean)
		reference, _ := new(big.Rat).SetString(*anchor.Mean)
		out.Bounded = score.BoundedHigher(candidate, reference)
		if out.Bounded == nil {
			out.Pending = "judge anchor credit must be positive"
		}
	}
	return out
}
