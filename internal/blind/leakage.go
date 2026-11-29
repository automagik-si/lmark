package blind

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	rand "math/rand/v2"
	"slices"
	"strings"
	"syscall"

	"automagik.si/lmark/internal/integrity"
	"automagik.si/lmark/internal/probe"
)

const (
	TrialCount   = 100
	DecisionRule = "binomial-one-sided-95-upper-plus-0.10/1"
	ChanceDouble = "chance-double/1"
	MarkerDouble = "marker-double/1"
	cohorts      = "blind/cohorts"
	decisions    = "blind/leakage-decisions"
)

type Build struct {
	Run      string `json:"run_id"`
	Revision string `json:"verified_revision"`
}

type System struct {
	ID     string  `json:"id"`
	Builds []Build `json:"independent_builds"`
}

type JudgePin struct {
	ID      string            `json:"pin"`
	Seed    string            `json:"seed,omitempty"`
	Markers map[string]string `json:"planted_markers,omitempty"`
}

type CohortPlan struct {
	Version      string     `json:"version"`
	Task         string     `json:"task"`
	TaskVersion  string     `json:"task_version"`
	Starter      string     `json:"starter_sha256"`
	Policy       string     `json:"policy_sha256"`
	Request      string     `json:"trusted_request_sha256"`
	View         string     `json:"view"`
	Recipient    string     `json:"recipient"`
	Paired       bool       `json:"paired"`
	Seed         string     `json:"seed"`
	Systems      []System   `json:"systems"`
	Judges       []JudgePin `json:"judge_pins"`
	GuessPrompt  string     `json:"guess_prompt"`
	DecisionRule string     `json:"decision_rule"`
	RepairOf     string     `json:"repair_of,omitempty"`
}

type Draw struct {
	Number     int      `json:"trial"`
	Target     Build    `json:"target"`
	Truth      string   `json:"target_system"`
	Companion  *Build   `json:"companion,omitempty"`
	Side       string   `json:"target_side"`
	Candidates []string `json:"candidate_order"`
}

type Cohort struct {
	Plan  CohortPlan `json:"registration"`
	Draws []Draw     `json:"frozen_draws"`
}

type Guess struct {
	System   string `json:"guess,omitempty"`
	Explicit bool   `json:"explicit_identity_leak,omitempty"`
	Cue      string `json:"private_cue,omitempty"`
	Missing  string `json:"missing_reason,omitempty"`
}

type Cell struct {
	Judge     string                    `json:"judge_pin"`
	View      string                    `json:"view"`
	Guesses   []Guess                   `json:"guesses"`
	Correct   int                       `json:"correct"`
	Valid     int                       `json:"denominator"`
	Confusion map[string]map[string]int `json:"confusion_matrix"`
	Upper95   float64                   `json:"upper_95"`
	PValue    float64                   `json:"upper_tail_p"`
	Explicit  bool                      `json:"explicit_identity_leak"`
	Pass      bool                      `json:"pass"`
}

type Decision struct {
	Version     string   `json:"version"`
	Eligibility string   `json:"eligibility"`
	Cohort      string   `json:"cohort_sha256"`
	Packages    []string `json:"packages"`
	Receipts    []string `json:"receipts"`
	Cells       []Cell   `json:"cells"`
	Hold        bool     `json:"hold"`
	Repair      string   `json:"repair,omitempty"`
}

func (p Packager) Register(ctx context.Context, plan CohortPlan) (string, error) {
	cohort, err := freeze(plan)
	if err != nil {
		return "", err
	}
	if err := p.checkRepair(plan); err != nil {
		return "", err
	}
	for _, system := range plan.Systems {
		for _, build := range system.Builds {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			run, err := p.open(ctx, RunPlan{ID: build.Run})
			if err != nil {
				return "", errors.New("registered build has no verified frozen source")
			}
			matches := run.pin.Revision == build.Revision && run.Record.Versions.Task == plan.Task &&
				run.pin.TaskVersion == plan.TaskVersion && run.pin.Starter == plan.Starter
			run.Close()
			if !matches {
				return "", errors.New("registered build differs from the pinned task, starter or revision")
			}
		}
	}
	return p.Store.Put(cohorts, cohort)
}

func freeze(plan CohortPlan) (Cohort, error) {
	if plan.Version != "blind-cohort/1" || plan.View != View || plan.DecisionRule != DecisionRule ||
		!label(plan.Task) || !label(plan.Recipient) || !probe.IsDigest(plan.TaskVersion) || !probe.IsDigest(plan.Starter) ||
		!probe.IsDigest(plan.Policy) || !probe.IsDigest(plan.Request) || len(plan.Systems) < 2 || len(plan.Systems) > 100 ||
		len(plan.Judges) == 0 || len(plan.Judges) > 2 || strings.TrimSpace(plan.GuessPrompt) == "" || len(plan.GuessPrompt) > 4096 {
		return Cohort{}, errors.New("invalid private leakage registration")
	}
	random, err := seeded(plan.Seed)
	if err != nil {
		return Cohort{}, err
	}
	var candidates []string
	bySystem := map[string][]Build{}
	runIDs, revisions := map[string]bool{}, map[string]bool{}
	for _, system := range plan.Systems {
		if !label(system.ID) || bySystem[system.ID] != nil || len(system.Builds) == 0 || len(system.Builds) > 500 {
			return Cohort{}, errors.New("invalid or duplicate cohort system or build pool")
		}
		for _, build := range system.Builds {
			if !integrity.ValidRunID(build.Run) || !strings.HasPrefix(build.Run, plan.Task+"/"+system.ID+"/") ||
				!probe.IsDigest(build.Revision) || runIDs[build.Run] || revisions[build.Revision] {
				return Cohort{}, errors.New("cohort builds must have distinct run IDs and verified revisions for their system")
			}
			runIDs[build.Run], revisions[build.Revision] = true, true
		}
		candidates = append(candidates, system.ID)
		bySystem[system.ID] = slices.Clone(system.Builds)
		permute(random, bySystem[system.ID])
	}
	if err := checkJudgePins(plan.Judges, candidates); err != nil {
		return Cohort{}, err
	}
	var sides [TrialCount]string
	for i := range sides {
		sides[i] = "A"
		if plan.Paired && i >= TrialCount/2 {
			sides[i] = "B"
		}
	}
	permute(random, sides[:])
	cohort := Cohort{Plan: plan, Draws: make([]Draw, 0, TrialCount)}
	take := func(system string) (Build, error) {
		pool := bySystem[system]
		if len(pool) == 0 {
			return Build{}, errors.New("frozen draws exceed an independent build reserve")
		}
		bySystem[system] = pool[1:]
		return pool[0], nil
	}
	// Draw system labels independently, then consume distinct builds from
	// already shuffled pools. Exhaustion fails the registration without a redraw.
	for i, side := range sides {
		truth := candidates[random.IntN(len(candidates))]
		target, err := take(truth)
		if err != nil {
			return Cohort{}, err
		}
		draw := Draw{Number: i + 1, Target: target, Truth: truth, Side: side, Candidates: slices.Clone(candidates)}
		if plan.Paired {
			companion, err := take(candidates[random.IntN(len(candidates))])
			if err != nil {
				return Cohort{}, err
			}
			draw.Companion = &companion
		}
		permute(random, draw.Candidates)
		cohort.Draws = append(cohort.Draws, draw)
	}
	return cohort, nil
}

func seeded(seed string) (*rand.Rand, error) {
	raw, err := hex.DecodeString(seed)
	if err != nil || len(raw) != 32 {
		return nil, errors.New("leakage seed must be 32 bytes in hex")
	}
	return rand.New(rand.NewChaCha8([32]byte(raw))), nil
}

func permute[T any](r *rand.Rand, options []T) {
	r.Shuffle(len(options), func(i, j int) { options[i], options[j] = options[j], options[i] })
}

func checkJudgePins(judges []JudgePin, systems []string) error {
	seen := map[string]bool{}
	for _, judge := range judges {
		if seen[judge.ID] {
			return errors.New("duplicate leakage judge pin")
		}
		seen[judge.ID] = true
		switch judge.ID {
		case ChanceDouble:
			if _, err := seeded(judge.Seed); err != nil || len(judge.Markers) != 0 {
				return errors.New("chance judge requires only its pre-registered seed")
			}
		case MarkerDouble:
			if judge.Seed != "" || len(judge.Markers) != len(systems) {
				return errors.New("marker judge requires one planted marker per system")
			}
			for _, system := range systems {
				marker := judge.Markers[system]
				if len(strings.TrimSpace(marker)) < 8 || !label(marker) {
					return errors.New("invalid planted marker")
				}
				for other, otherMarker := range judge.Markers {
					if other != system && strings.Contains(otherMarker, marker) {
						return errors.New("planted markers must be unambiguous")
					}
				}
			}
		default:
			return errors.New("leakage rehearsal supports only pinned private doubles")
		}
	}
	return nil
}

func (p Packager) checkRepair(plan CohortPlan) error {
	if plan.RepairOf == "" {
		return nil
	}
	used := map[string]bool{}
	for _, system := range plan.Systems {
		for _, build := range system.Builds {
			used[build.Run], used[build.Revision] = true, true
		}
	}
	for from := plan.RepairOf; from != ""; {
		old, err := readObject[Decision](p.Store, decisions, from, 16<<20)
		if err != nil || old.Version != "blind-leakage/1" || !old.Hold {
			return errors.New("repair requires an archived held leakage decision")
		}
		prev, err := readObject[Cohort](p.Store, cohorts, old.Cohort, 16<<20)
		if err != nil || prev.Plan.Task != plan.Task || prev.Plan.TaskVersion != plan.TaskVersion ||
			prev.Plan.Starter != plan.Starter || prev.Plan.View != plan.View || prev.Plan.Paired != plan.Paired ||
			prev.Plan.Policy == plan.Policy {
			return errors.New("repair requires a revised policy for the same task and view")
		}
		for _, system := range prev.Plan.Systems {
			for _, b := range system.Builds {
				if used[b.Run] || used[b.Revision] {
					return errors.New("repair requires a fresh held-out build pool")
				}
			}
		}
		from = prev.Plan.RepairOf
	}
	return nil
}

type trialInput struct {
	body    []byte
	receipt string
}

func (p Packager) trial(ctx context.Context, plan CohortPlan, draw Draw, pin string) (trialInput, error) {
	b, err := p.loadPackage(pin)
	if err != nil || b.Task != plan.Task || b.TaskVersion != plan.TaskVersion || b.Starter != plan.Starter ||
		b.Policy != plan.Policy || b.Request != plan.Request || b.View != plan.View || b.Recipient != plan.Recipient ||
		len(b.Sides) != 1+boolInt(plan.Paired) || !matchesBuild(b.Sides[0], draw.Target) {
		return trialInput{}, errors.New("package does not match the frozen trial")
	}
	order := "A"
	if draw.Companion != nil {
		if !matchesBuild(b.Sides[1], *draw.Companion) {
			return trialInput{}, errors.New("companion does not match the frozen trial")
		}
		order = "AB"
		if draw.Side == "B" {
			order = "BA"
		}
	}
	input := trialInput{receipt: b.Orders[order]}
	input.body, _, err = p.checked(ctx, pin, plan.Recipient, order)
	return input, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func matchesBuild(side packageSide, build Build) bool {
	return side.Source.RunID == build.Run && side.Source.Revision == build.Revision
}

type judgeInput struct {
	Body       []byte
	Side       string
	Candidates []string
	Prompt     string
}

func newDouble(pin JudgePin) func(judgeInput) Guess {
	if pin.ID == ChanceDouble {
		random, _ := seeded(pin.Seed)
		return func(in judgeInput) Guess {
			return Guess{System: in.Candidates[random.IntN(len(in.Candidates))]}
		}
	}
	return func(in judgeInput) Guess {
		var body request
		if json.Unmarshal(in.Body, &body) != nil {
			return Guess{Missing: "checked body could not be read by the double"}
		}
		for _, side := range body.Sides {
			if side.Side != in.Side {
				continue
			}
			raw, _ := json.Marshal(side)
			for _, candidate := range in.Candidates {
				if bytes.Contains(raw, []byte(pin.Markers[candidate])) {
					return Guess{System: candidate, Explicit: true, Cue: pin.Markers[candidate]}
				}
			}
		}
		return Guess{System: in.Candidates[0]}
	}
}

type PackageSet struct {
	Version  string   `json:"version"`
	Cohort   string   `json:"cohort_sha256"`
	Packages []string `json:"packages_in_trial_order"`
}

func (p Packager) Evaluate(ctx context.Context, input PackageSet) (string, bool, error) {
	cohort, err := readObject[Cohort](p.Store, cohorts, input.Cohort, 16<<20)
	if err != nil || input.Version != "blind-trial-packages/1" || len(input.Packages) != TrialCount {
		return "", true, errors.New("leakage evaluation requires 100 package slots and a frozen cohort")
	}
	frozen, err := freeze(cohort.Plan)
	if err != nil || !same(cohort, frozen) {
		return "", true, errors.New("frozen cohort does not match its registration")
	}
	// A completed cohort can replay only the same decision. Serialize the
	// evaluation with an ordinary private directory lock.
	folder := objectPath("blind/cohort-results", input.Cohort)
	if err := p.Store.MkdirAll(folder, 0o700); err != nil {
		return "", true, err
	}
	lock, err := p.Store.Open(folder)
	if err != nil {
		return "", true, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return "", true, errors.New("this frozen cohort is already being evaluated")
	}
	index := folder + "/decision.json"
	var previous string
	if err := p.Store.ReadJSON(index, &previous); err == nil {
		d, err := readObject[Decision](p.Store, decisions, previous, 16<<20)
		if err == nil && d.Cohort == input.Cohort && slices.Equal(d.Packages, input.Packages) {
			return previous, d.Hold, nil
		}
		return "", true, errors.New("frozen cohort already has a different or unreadable decision")
	} else if !errors.Is(err, syscall.ENOENT) {
		return "", true, err
	}
	decision, err := evaluate(ctx, input, cohort, func(ctx context.Context, draw Draw, pin string) (trialInput, error) {
		return p.trial(ctx, cohort.Plan, draw, pin)
	})
	if err != nil {
		return "", true, err
	}
	digest, err := p.Store.Put(decisions, decision)
	if err == nil {
		err = p.Store.Publish(index, digest)
	}
	return digest, decision.Hold, err
}

func evaluate(ctx context.Context, input PackageSet, cohort Cohort, load func(context.Context, Draw, string) (trialInput, error)) (Decision, error) {
	d := Decision{Version: "blind-leakage/1", Eligibility: eligibility, Cohort: input.Cohort, Packages: input.Packages,
		Receipts: make([]string, TrialCount)}
	var judges []func(judgeInput) Guess
	for _, pin := range cohort.Plan.Judges {
		judges = append(judges, newDouble(pin))
		cell := Cell{Judge: pin.ID, View: cohort.Plan.View, Confusion: map[string]map[string]int{}}
		for _, truth := range cohort.Plan.Systems {
			cell.Confusion[truth.ID] = map[string]int{}
			for _, guess := range cohort.Plan.Systems {
				cell.Confusion[truth.ID][guess.ID] = 0
			}
		}
		d.Cells = append(d.Cells, cell)
	}
	for i, draw := range cohort.Draws {
		if err := ctx.Err(); err != nil {
			return d, err
		}
		data, err := load(ctx, draw, input.Packages[i])
		d.Receipts[i] = data.receipt
		for j, judge := range judges {
			guess := Guess{Missing: "checked body unavailable"}
			if err == nil {
				guess = judge(judgeInput{data.body, draw.Side, slices.Clone(draw.Candidates), cohort.Plan.GuessPrompt})
			}
			cell := &d.Cells[j]
			if guess.Missing == "" && slices.Contains(draw.Candidates, guess.System) {
				cell.Valid++
				cell.Confusion[draw.Truth][guess.System]++
				if guess.System == draw.Truth {
					cell.Correct++
				}
			} else if guess.Missing == "" {
				guess.Missing = "invalid system guess"
			}
			cell.Explicit = cell.Explicit || guess.Explicit
			cell.Guesses = append(cell.Guesses, guess)
		}
	}
	if err := ctx.Err(); err != nil {
		return d, err
	}
	for i := range d.Cells {
		cell := &d.Cells[i]
		chance := 1 / float64(len(cohort.Plan.Systems))
		cell.Upper95, cell.PValue = upper95(cell.Correct, cell.Valid), binomialRange(cell.Valid, cell.Correct, cell.Valid, chance)
		cell.Pass = cell.Valid == TrialCount && !cell.Explicit && cell.PValue >= 0.05 && cell.Upper95 <= chance+0.10
		d.Hold = d.Hold || !cell.Pass
	}
	if d.Hold {
		d.Repair = "Hold the view and its judgments. Inspect private cues, retain these receipts, and register a fresh held-out cohort under a revised policy."
	}
	return d, nil
}

func upper95(correct, n int) float64 {
	if correct == n {
		return 1
	}
	low, high := 0.0, 1.0
	for range 60 {
		p := (low + high) / 2
		if binomialRange(n, 0, correct, p) > 0.05 {
			low = p
		} else {
			high = p
		}
	}
	return (low + high) / 2
}

func binomialRange(n, low, high int, p float64) float64 {
	if p == 0 || p == 1 {
		k := 0
		if p == 1 {
			k = n
		}
		if k >= low && k <= high {
			return 1
		}
		return 0
	}
	logFactorial, _ := math.Lgamma(float64(n + 1))
	var total float64
	for k := low; k <= high; k++ {
		a, _ := math.Lgamma(float64(k + 1))
		b, _ := math.Lgamma(float64(n - k + 1))
		total += math.Exp(logFactorial - a - b + float64(k)*math.Log(p) + float64(n-k)*math.Log1p(-p))
	}
	return min(total, 1)
}
