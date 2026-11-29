package probe

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/gate"
)

var taskFilter = []string{"Task", "Select task", "Benchmark"}

func (n *navigator) chooseTask(ctx context.Context, d *fixtureData, id string) error {
	return n.selectOption(ctx, taskFilter, []string{d.Tasks[id].Title, id})
}

func (n *navigator) runPage(ctx context.Context, d *fixtureData, id string) (page, error) {
	r := d.Runs[id]
	base, err := n.open(ctx, "leaderboard")
	if err != nil {
		return page{}, err
	}
	if len(candidates(base, "link", id)) == 0 {
		for _, e := range base.Elements {
			if e.Role == "disclosure" && (named(e.Name, "Runs for "+r.System.Name, "Runs for "+r.System.ID) ||
				contains(e.Name, "run") && contains(e.Name, r.System.Name)) {
				if err := n.activate(ctx, e); err != nil {
					return page{}, err
				}
				break
			}
		}
	}
	current, err := n.snapshot(ctx)
	if err != nil {
		return page{}, err
	}
	if len(candidates(current, "link", id)) == 0 {
		if len(candidates(current, "link", r.System.Name, r.System.ID)) != 0 {
			e, err := n.find(ctx, "link", r.System.Name, r.System.ID)
			if err != nil {
				return page{}, err
			}
			if _, err := n.followWhen(ctx, e, func(p page) bool { return len(candidates(p, "link", id)) != 0 }); err != nil {
				return page{}, err
			}
		} else if _, err := n.taskPage(ctx, d, r.Task); err != nil {
			return page{}, err
		}
	}
	e, err := n.find(ctx, "link", id)
	if err != nil {
		return page{}, err
	}
	return n.followWhen(ctx, e, func(p page) bool { return identifiesRun(p, id) })
}

func identifiesRun(p page, id string) bool {
	if named(field(p, "Run", "Run ID"), id) || len(candidates(p, "heading", id, "Run "+id)) > 0 {
		return true
	}
	return slices.ContainsFunc(p.Blocks, func(block string) bool { return named(block, id, "Run "+id) })
}

func (n *navigator) taskPage(ctx context.Context, d *fixtureData, id string) (page, error) {
	if _, err := n.open(ctx, "tasks"); err != nil {
		return page{}, err
	}
	e, err := n.find(ctx, "link", d.Tasks[id].Title, id)
	if err != nil {
		return page{}, err
	}
	return n.followWhen(ctx, e, func(p page) bool {
		return contains(p.Text, d.Tasks[id].Title) && len(candidates(p, "heading", "Runs", "Task prompt", "Scoring")) != 0
	})
}

func (n *navigator) compare(ctx context.Context, d *fixtureData, task string, reverse bool) (page, error) {
	if _, err := n.open(ctx, "compare"); err != nil {
		return page{}, err
	}
	pair := slices.Clone(d.Pair[task])
	if reverse {
		slices.Reverse(pair)
	}
	for i, id := range pair {
		name := "Run " + strconv.Itoa(i+1)
		if err := n.selectOption(ctx, []string{name}, []string{id, id + " · " + d.Runs[id].System.Name}); err != nil {
			return page{}, err
		}
	}
	button, err := n.find(ctx, "button", "Compare selected runs", "Compare", "Apply selection")
	if err != nil {
		return page{}, err
	}
	if err := n.activate(ctx, button); err != nil {
		return page{}, err
	}
	p, err := n.wait(ctx, "load compared runs", func(p page) bool {
		videos := videoSources(p)
		return len(videos) >= 2 && n.mediaMatches(ctx, videos[0], d.Runs[pair[0]], d.Runs[pair[0]].Artifacts.Video.Path) &&
			n.mediaMatches(ctx, videos[1], d.Runs[pair[1]], d.Runs[pair[1]].Artifacts.Video.Path)
	})
	if err != nil {
		return p, err
	}
	wipe, err := n.find(ctx, "slider", "Wipe position", "Wipe", "Frame wipe", "Comparison wipe")
	if err != nil {
		return p, err
	}
	if n.keyboard {
		if err := n.focus(ctx, wipe); err != nil {
			return p, err
		}
		if err := n.key(ctx, "ArrowRight"); err != nil {
			return p, err
		}
	} else {
		box, err := n.hitPoint(ctx, wipe, "[.75,.25,.5]")
		if err != nil {
			return p, err
		}
		n.observations = append(n.observations, box, wipe)
		if !box.Clear {
			return p, missing("wipe control is covered")
		}
		if err := n.browser.Click(ctx, box.X, box.Y); err != nil {
			return p, err
		}
	}
	p, err = n.wait(ctx, "observe wipe position change", func(p page) bool {
		for _, e := range candidates(p, "slider", wipe.Name) {
			if e.Value != "" && e.Value != wipe.Value {
				return true
			}
		}
		return false
	})
	if err == nil && n.keyboard {
		err = n.leaveFocus(ctx, wipe)
	}
	return p, err
}

func (n *navigator) leaveFocus(ctx context.Context, from element) error {
	if err := n.key(ctx, "Tab"); err != nil {
		return err
	}
	_, err := n.wait(ctx, "leave interactive control", func(p page) bool {
		for _, e := range p.Elements {
			if e.Focused && e.FocusVisible && (e.Name != from.Name || e.Role != from.Role) {
				n.observations = append(n.observations, e)
				return true
			}
		}
		return false
	})
	return err
}

func videoSources(p page) []string {
	var videos []string
	for _, m := range p.Media {
		if m.Role == "video" {
			videos = append(videos, m.URL)
		}
	}
	return videos
}
func (n *navigator) mediaMatches(ctx context.Context, raw string, r fixtureRun, artifact string) bool {
	if raw == "" || r.Media[artifact] == "" {
		return false
	}
	if n.resources == nil {
		n.resources = map[string]string{}
	}
	digest, ok := n.resources[raw]
	if !ok {
		budget, cancel := context.WithTimeout(ctx, 10*time.Second)
		digest, _ = n.browser.ResourceDigest(budget, raw)
		cancel()
		n.resources[raw] = digest
	}
	return digest != "" && digest == r.Media[artifact]
}

func (n *navigator) vote(ctx context.Context, d *fixtureData, task string, reverse bool) (page, error) {
	if _, err := n.open(ctx, "arena"); err != nil {
		return page{}, err
	}
	if err := n.chooseTask(ctx, d, task); err != nil {
		return page{}, err
	}
	pair := slices.Clone(d.Pair[task])
	if reverse {
		slices.Reverse(pair)
	}
	view, err := n.wait(ctx, "observe both blind outputs", func(p page) bool { return len(videoSources(p)) == 2 })
	if err != nil {
		return view, err
	}
	for _, m := range view.Media {
		if m.Role == "video" && (contains(m.Name, d.Runs[pair[0]].System.Name) || contains(m.Name, d.Runs[pair[1]].System.Name)) {
			return view, missing("arena disclosed an identity before voting")
		}
	}
	sources := videoSources(view)
	for i, id := range pair {
		if !n.mediaMatches(ctx, sources[i], d.Runs[id], d.Runs[id].Artifacts.Video.Path) {
			n.observations = append(n.observations, view)
			return view, uncertain("blind arena does not expose the seeded side order through its controls")
		}
	}
	choices := []string{"Vote A", "Vote B", "Tie", "Both bad"}
	for _, choice := range choices {
		if e := candidates(view, "button", choice); len(e) != 1 || !e[0].Disabled {
			return view, missing("ballot choices did not enforce the initial viewing prerequisite")
		}
	}
	start := time.Now()
	for _, side := range []string{"A", "B"} {
		watch, err := n.find(ctx, "button", "Play output "+side, "Watch output "+side)
		if err != nil {
			return view, err
		}
		if err := n.activate(ctx, watch); err != nil {
			return view, err
		}
		start = time.Now()
	}
	view, err = n.wait(ctx, "unlock ballot after both outputs are viewed", func(p page) bool {
		vote := candidates(p, "button", choices[0])
		return len(vote) == 1 && !vote[0].Disabled
	})
	if err != nil {
		return view, err
	}
	if time.Since(start)+250*time.Millisecond < time.Duration(d.Tasks[task].Arena.Minimum)*time.Millisecond {
		return view, missing("ballot unlocked before minimum viewing time")
	}
	button := candidates(view, "button", choices[0])[0]
	if err := n.activate(ctx, button); err != nil {
		return view, err
	}
	view, err = n.wait(ctx, "reveal identities after local vote", func(p page) bool {
		return contains(p.Text, "Output A · "+d.Runs[pair[0]].System.Name) &&
			contains(p.Text, "Output B · "+d.Runs[pair[1]].System.Name)
	})
	if err == nil && n.keyboard {
		err = n.leaveFocus(ctx, button)
	}
	return view, err
}

func (n *navigator) leaderboardAction(ctx context.Context, d *fixtureData) (page, error) {
	if _, err := n.open(ctx, "leaderboard"); err != nil {
		return page{}, err
	}
	tasks := make([]string, 0, len(d.Tasks))
	for id := range d.Tasks {
		tasks = append(tasks, id)
	}
	slices.Sort(tasks)
	if err := n.chooseTask(ctx, d, tasks[0]); err != nil {
		return page{}, err
	}
	if !n.keyboard {
		return n.snapshot(ctx)
	}
	p, err := n.runPage(ctx, d, d.Pair[tasks[0]][0])
	if err != nil {
		return p, err
	}
	if err := n.browser.Back(ctx); err != nil {
		return p, err
	}
	return n.open(ctx, "leaderboard")
}

func (n *navigator) chart(ctx context.Context, d *fixtureData, c navigationCase) (page, error) {
	if _, err := n.open(ctx, "charts"); err != nil {
		return page{}, err
	}
	if c.Task != "" {
		if err := n.chooseTask(ctx, d, c.Task); err != nil {
			return page{}, err
		}
	}
	if c.Axis != "" {
		names := map[string][]string{"cost_usd": {"Cost", "Cost (USD)"}, "wall_s": {"Time", "Time (seconds)", "Time (s)"}, "output_tokens": {"Output tokens", "Tokens"}}
		if err := n.selectOption(ctx, []string{"Measure", "Axis", "Horizontal axis"}, names[c.Axis]); err != nil {
			return page{}, err
		}
	}
	return n.snapshot(ctx)
}

func (n *navigator) primary(ctx context.Context, d *fixtureData, c navigationCase, reverse, exercise bool) (page, error) {
	switch c.Surface {
	case "run":
		return n.runPage(ctx, d, c.Run)
	case "tasks":
		return n.taskPage(ctx, d, c.Task)
	case "compare":
		if exercise {
			return n.compare(ctx, d, c.Task, reverse)
		}
	case "arena":
		if exercise {
			return n.vote(ctx, d, c.Task, reverse)
		}
		if _, err := n.open(ctx, "arena"); err != nil {
			return page{}, err
		}
		if err := n.chooseTask(ctx, d, c.Task); err != nil {
			return page{}, err
		}
		return n.snapshot(ctx)
	case "leaderboard":
		if exercise {
			return n.leaderboardAction(ctx, d)
		}
	case "charts":
		p, err := n.chart(ctx, d, c)
		if !exercise || err != nil {
			return p, err
		}
		for _, e := range p.Elements {
			if e.Role == "link" && strings.Contains(e.Name, " · ") && strings.Contains(e.Name, "lmark") {
				return n.follow(ctx, e)
			}
		}
		return p, missing("no identifiable chart point was available")
	}
	return n.open(ctx, c.Surface)
}

func observeNavigation(ctx context.Context, b *gate.Browser, id string, c navigationCase, d, other *fixtureData, axe, seed string) gate.BrowserResult {
	n := &navigator{browser: b, keyboard: id == "viewer.keyboard"}
	var checks assertions
	var err error
	run := func(c navigationCase) error {
		reverse := Digest([]byte(seed + "\x00" + c.Task))[7] < '8'
		switch id {
		case "viewer.data":
			return n.data(ctx, d, other, c, &checks)
		case "viewer.bt":
			return n.bt(ctx, d, c, &checks)
		case "viewer.pareto":
			return n.pareto(ctx, d, c, &checks)
		case "viewer.distribution":
			return n.distribution(ctx, d, c, &checks)
		case "viewer.offline":
			return n.offline(ctx, d, c, reverse, &checks)
		case "viewer.layout":
			return n.layout(ctx, d, c, &checks)
		case "viewer.keyboard":
			_, err := n.primary(ctx, d, c, reverse, true)
			return err
		case "viewer.contrast":
			return n.contrast(ctx, d, c, axe, &checks)
		default:
			return uncertain("navigation adapter unavailable")
		}
	}
	if c.Task == "" && slices.Contains([]string{"run", "tasks", "compare", "arena"}, c.Surface) {
		tasks := make([]string, 0, len(d.Tasks))
		for task := range d.Tasks {
			tasks = append(tasks, task)
		}
		slices.SortFunc(tasks, func(a, b string) int {
			return strings.Compare(Digest([]byte(seed+a)), Digest([]byte(seed+b)))
		})
		var firstErr error
		for i, task := range tasks {
			if i > 0 {
				budget, cancel := context.WithTimeout(ctx, actionLimit)
				err = b.Fresh(budget)
				cancel()
				if err != nil {
					break
				}
			}
			c.Task, c.Run = task, d.Pair[task][0]
			n.reached = false
			if err := run(c); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if err == nil {
			err = firstErr
		}
		if err != nil {
			n.reached = false
		}
	} else {
		err = run(c)
	}
	result := gate.BrowserResult{Outcome: "pass", Reason: "required browser observations matched", NavigationReached: n.reached, Evidence: map[string]any{
		"plan": navigationVersion, "actions": n.steps, "observations": n.observations, "assertions": checks,
	}}
	if err != nil {
		var p problem
		if errors.As(err, &p) {
			result.Outcome, result.Reason = p.outcome, p.reason
		} else {
			result.Outcome, result.Reason = "unverified", "browser adapter could not obtain a complete observation"
		}
		return result
	}
	for _, a := range checks {
		if !a.Pass {
			result.Outcome, result.Reason = "fail", "one or more browser assertions did not match"
			break
		}
	}
	return result
}
