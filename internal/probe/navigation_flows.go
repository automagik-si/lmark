package probe

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/gate"
)

var taskFilter = []string{"Task", "Select task", "Benchmark", "Arena task", "Pair task"}

func (n *navigator) chooseTask(ctx context.Context, d *fixtureData, id string) error {
	if err := n.selectOption(ctx, taskFilter, []string{d.Tasks[id].Title, id}); err != nil {
		return err
	}
	p, err := n.snapshot(ctx)
	if err != nil {
		return err
	}
	buttons := candidates(p, "button", "Apply filters", "Show charts")
	if len(buttons) == 0 {
		return nil
	}
	if len(buttons) > 1 {
		return uncertain("multiple task filter submit controls")
	}
	if current, err := url.Parse(p.URL); err == nil && current.Query().Get("task") == id {
		return nil
	}
	if err := n.activate(ctx, buttons[0]); err != nil {
		return err
	}
	_, err = n.wait(ctx, "apply task filter", func(q page) bool {
		return q.Ready == "complete" && q.URL != p.URL
	})
	return err
}

func (n *navigator) runPage(ctx context.Context, d *fixtureData, id string) (page, error) {
	r := d.Runs[id]
	base, err := n.open(ctx, "leaderboard")
	if err != nil {
		return page{}, err
	}
	if len(runLinks(base, r)) == 0 {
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
	if len(runLinks(current, r)) == 0 {
		if len(systemLinks(current, r.System.Name, r.System.ID)) != 0 {
			e, err := n.findMatching(ctx, "link", func(p page) []element { return systemLinks(p, r.System.Name, r.System.ID) })
			if err != nil {
				return page{}, err
			}
			if _, err := n.followWhen(ctx, e, func(p page) bool { return len(runLinks(p, r)) != 0 }); err != nil {
				return page{}, err
			}
		} else if _, err := n.taskPage(ctx, d, r.Task); err != nil {
			return page{}, err
		}
	}
	e, err := n.findMatching(ctx, "link", func(p page) []element { return runLinks(p, r) })
	if err != nil {
		return page{}, err
	}
	return n.followWhen(ctx, e, func(p page) bool { return identifiesFixtureRun(p, r) })
}

// A full run ID in a rendered link destination can disambiguate a
// human-readable run number. The driver always activates the observed link.
func linkNamesRun(raw, id string) bool {
	u, err := url.Parse(raw)
	if err != nil || id == "" {
		return false
	}
	path := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".html")
	return strings.HasSuffix(path, "/"+id)
}

func runLinks(p page, r fixtureRun) []element {
	return slices.DeleteFunc(slices.Clone(p.Elements), func(e element) bool {
		return e.Role != "link" || !(named(e.Name, r.ID) || linkNamesRun(e.Href, r.ID))
	})
}

func systemLinks(p page, name, id string) []element {
	return slices.DeleteFunc(slices.Clone(p.Elements), func(e element) bool {
		return e.Role != "link" || !(named(e.Name, name, id) ||
			e.Parent == "main" && name != "" && strings.HasPrefix(normalized(e.Name), normalized(name)+" "))
	})
}

func identifiesFixtureRun(p page, r fixtureRun) bool {
	if identifiesRun(p, r.ID) {
		return true
	}
	i := strings.LastIndexByte(r.ID, '/')
	if i < 0 || r.System.Model == "" || !linkNamesRun(p.URL, r.ID) {
		return false
	}
	return len(candidates(p, "heading", "Run "+r.ID[i+1:]+" · "+r.System.Model)) != 0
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
		return len(candidates(p, "heading", d.Tasks[id].Title, id)) != 0 &&
			len(candidates(p, "heading", "Runs", "Results", "Task prompt", "Scoring")) != 0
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
	button, err := n.find(ctx, "button", "Compare selected runs", "Compare runs", "Compare", "Apply selection")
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
	wipe, err := n.find(ctx, "slider", "Wipe position", "Wipe", "Frame wipe", "Comparison wipe", "Wipe between runs")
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

type flowActions struct {
	reverse bool
	ballot  int
}

func (n *navigator) arenaPair(ctx context.Context, p page, d *fixtureData, task string) ([2]string, error) {
	var pair [2]string
	var side int
	for _, m := range p.Media {
		if m.Role != "video" {
			continue
		}
		if side == len(pair) {
			return pair, missing("arena displayed more than two outputs")
		}
		for _, id := range d.Pair[task] {
			r := d.Runs[id]
			if n.mediaMatches(ctx, m.URL, r, r.Artifacts.Video.Path) {
				if pair[side] != "" {
					return pair, uncertain("arena media digest identifies multiple eligible runs")
				}
				pair[side] = id
			}
		}
		side++
	}
	if pair[0] == "" || pair[1] == "" || pair[0] == pair[1] {
		n.observations = append(n.observations, p.Media)
		return pair, missing("arena displayed a different run pair")
	}
	return pair, nil
}

func arenaRevealed(p page, d *fixtureData, pair [2]string) bool {
	return contains(p.Text, "Output A · "+d.Runs[pair[0]].System.Name) &&
		contains(p.Text, "Output B · "+d.Runs[pair[1]].System.Name)
}

func (n *navigator) vote(ctx context.Context, d *fixtureData, task string, actions flowActions) (page, error) {
	if _, err := n.open(ctx, "arena"); err != nil {
		return page{}, err
	}
	if err := n.chooseTask(ctx, d, task); err != nil {
		return page{}, err
	}
	view, err := n.wait(ctx, "observe both blind outputs", func(p page) bool { return len(videoSources(p)) == 2 })
	if err != nil {
		return view, err
	}
	pair, err := n.arenaPair(ctx, view, d, task)
	if err != nil {
		return view, err
	}
	for _, m := range view.Media {
		for _, id := range pair {
			if m.Role == "video" && (contains(m.Name, d.Runs[id].System.Name) || contains(m.Label, d.Runs[id].System.Name) ||
				contains(m.Name, id) || contains(m.Label, id)) {
				return view, missing("arena disclosed an identity before voting")
			}
		}
	}
	choices := []string{"Vote A", "Vote B", "Tie", "Both bad"}
	for _, choice := range choices {
		if e := candidates(view, "button", choice); len(e) != 1 || !e[0].Disabled {
			return view, missing("ballot choices did not enforce the initial viewing prerequisite")
		}
	}
	play := []string{"A", "B"}
	if actions.reverse {
		slices.Reverse(play)
	}
	n.observations = append(n.observations, map[string]any{"arena_runs_by_side": pair, "play_order": play, "ballot_choice": choices[actions.ballot]})
	var lastPlay time.Time
	for _, side := range play {
		watch, err := n.find(ctx, "button", "Play output "+side, "Watch output "+side)
		if err != nil {
			return view, err
		}
		lastPlay = time.Now()
		if err := n.activate(ctx, watch); err != nil {
			return view, err
		}
	}
	choice := choices[actions.ballot]
	view, err = n.wait(ctx, "unlock ballot after both outputs are viewed", func(p page) bool {
		for _, choice := range choices {
			if vote := candidates(p, "button", choice); len(vote) != 1 || vote[0].Disabled {
				return false
			}
		}
		return true
	})
	if err != nil {
		return view, err
	}
	elapsed := time.Since(lastPlay)
	need := time.Duration(d.Tasks[task].Arena.Minimum) * time.Millisecond
	n.observations = append(n.observations, map[string]any{"viewing_elapsed_ms": elapsed.Milliseconds(), "minimum_viewing_ms": need.Milliseconds()})
	if elapsed < need {
		return view, missing("ballot unlocked before minimum viewing time")
	}
	button := candidates(view, "button", choice)[0]
	if err := n.activate(ctx, button); err != nil {
		return view, err
	}
	view, err = n.wait(ctx, "reveal identities after local vote", func(p page) bool { return arenaRevealed(p, d, pair) })
	if err != nil {
		return view, err
	}
	if n.keyboard {
		if err := n.leaveFocus(ctx, button); err != nil {
			return view, err
		}
	}
	budget, cancel := context.WithTimeout(ctx, actionLimit)
	err = n.browser.Reload(budget)
	cancel()
	if err != nil {
		return view, err
	}
	if err := n.chooseTask(ctx, d, task); err != nil {
		return view, err
	}
	return n.wait(ctx, "observe the stored ballot after reload", func(p page) bool {
		if !arenaRevealed(p, d, pair) {
			return false
		}
		for _, choice := range choices {
			if vote := candidates(p, "button", choice); len(vote) != 1 || !vote[0].Disabled {
				return false
			}
		}
		n.observations = append(n.observations, map[string]any{"stored_ballot_revealed": pair})
		return true
	})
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
		if err := n.chooseChartAxis(ctx, c.Axis); err != nil {
			return page{}, err
		}
	}
	return n.snapshot(ctx)
}

func (n *navigator) chooseChartAxis(ctx context.Context, axis string) error {
	names := map[string][]string{"cost_usd": {"Cost", "Cost (USD)"}, "wall_s": {"Time", "Time (seconds)", "Time (s)"}, "output_tokens": {"Output tokens", "Tokens"}}
	labels := []string{"Measure", "Axis", "Horizontal axis"}
	p, err := n.snapshot(ctx)
	if err != nil {
		return err
	}
	if len(candidates(p, "combobox", labels...)) != 0 {
		return n.selectOption(ctx, labels, names[axis])
	}
	if _, ok := matchingTable(p, systemsColumn, names[axis], scoreColumn, []string{"On frontier", "Frontier", "Pareto", "Pareto frontier"}); ok {
		return nil
	}
	e, err := n.find(ctx, "link", names[axis]...)
	if err != nil {
		return err
	}
	_, err = n.follow(ctx, e)
	return err
}

func (n *navigator) primary(ctx context.Context, d *fixtureData, c navigationCase, actions flowActions, exercise bool) (page, error) {
	switch c.Surface {
	case "run":
		return n.runPage(ctx, d, c.Run)
	case "tasks":
		return n.taskPage(ctx, d, c.Task)
	case "compare":
		if exercise {
			return n.compare(ctx, d, c.Task, actions.reverse)
		}
	case "arena":
		if exercise {
			return n.vote(ctx, d, c.Task, actions)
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
			if e.Role == "link" && e.Chart {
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
		digest := sha256.Sum256([]byte(seed + "\x00" + c.Task))
		actions := flowActions{reverse: digest[0]&1 == 1, ballot: int(digest[1] % 4)}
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
			return n.offline(ctx, d, c, actions, &checks)
		case "viewer.layout":
			return n.layout(ctx, d, c, &checks)
		case "viewer.keyboard":
			_, err := n.primary(ctx, d, c, actions, true)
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
