package probe

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var systemsColumn = []string{"System", "System name", "Model"}
var ratingColumn = []string{"Rating", "BT rating", "Bradley-Terry rating"}
var intervalColumn = []string{"95% interval", "95% CI", "Confidence interval"}
var scoreColumn = []string{"lmark", "lmark score", "Score", "Mean lmark"}
var rankColumn = []string{"Rank", "Ranking"}
var scoreDisplay = regexp.MustCompile(`(?i)^(?:lmark(?: score)?\s*[:=]?\s*([\d,.]+)|([\d,.]+)\s+lmark(?: score)?)$`)
var binPattern = regexp.MustCompile(`^\s*([+-]?\d+(?:\.\d+)?)\s*(≤|<=|<)\s*(?:lmark|score)\s*(≤|<=|<)\s*([+-]?\d+(?:\.\d+)?)\s+(\d+)\s*$`)

func runScore(p page) string {
	if value := field(p, scoreColumn...); value != "" {
		return value
	}
	var values []string
	for _, block := range p.Blocks {
		if m := scoreDisplay.FindStringSubmatch(block); m != nil {
			values = append(values, m[1]+m[2])
		}
	}
	if len(values) == 1 {
		return values[0]
	}
	return ""
}

func (n *navigator) data(ctx context.Context, d, other *fixtureData, c navigationCase, a *assertions) error {
	entry, err := n.open(ctx, "leaderboard")
	if err != nil {
		return err
	}
	if c.Run != "" && !contains(entry.Text, d.Runs[c.Run].System.Name) {
		a.check("run system listed on leaderboard", d.Runs[c.Run].System.Name, "", false)
		return nil
	}
	if other != nil {
		distinguished := false
		for id, name := range d.Names {
			if _, exists := other.Names[id]; !exists && contains(entry.Text, name) {
				distinguished = true
			}
		}
		a.check("fixture-only leaderboard identity", true, "", distinguished)
		for id, name := range other.Names {
			if _, exists := d.Names[id]; !exists {
				a.check("other-set leaderboard identity absent", name, "", !contains(entry.Text, name))
			}
		}
	}
	p, err := n.runPage(ctx, d, c.Run)
	if err != nil {
		return err
	}
	runURL := p.URL
	budget, cancel := context.WithTimeout(ctx, actionLimit)
	err = n.browser.Reload(budget)
	cancel()
	if err != nil {
		return err
	}
	p, err = n.wait(ctx, "reload permanent run page", func(p page) bool {
		return p.URL == runURL && p.Ready == "complete" && identifiesFixtureRun(p, d.Runs[c.Run])
	})
	if err != nil {
		return err
	}
	n.observations = append(n.observations, map[string]string{"run_url": p.URL})
	r, want := d.Runs[c.Run], d.Reference.Runs[c.Run]
	if other != nil {
		if _, inStarter := other.Runs[r.ID]; !inStarter {
			a.check("hidden-only run identity reached", r.ID, p.Text, contains(p.Text, r.ID))
		}
	}
	a.check("run identity", r.ID, p.Text, identifiesFixtureRun(p, r))
	a.check("run system", r.System.Name, p.Text, contains(p.Text, r.System.Name))
	gateLabel, opposite := "Gate passed", "Gate failed"
	if !r.Gate.Passed {
		gateLabel, opposite = opposite, gateLabel
	}
	a.check("gate status", gateLabel, p.Text, contains(p.Text, gateLabel) && !slices.ContainsFunc(p.Blocks, func(block string) bool { return strings.HasPrefix(normalized(block), normalized(opposite)) }))
	if !r.Gate.Passed {
		a.check("failed gate reason", r.Gate.Reason, p.Text, contains(p.Text, r.Gate.Reason))
	}
	a.number("run score", float64(want.Lmark), runScore(p), "points")
	a.interval("run score interval", want.Interval, field(p, intervalColumn...), "points")
	layerNames := map[string]string{"judge": "Judges", "self_use": "Self-use"}
	for key, value := range want.Layers {
		name := key
		if label := layerNames[key]; label != "" {
			name = label
		}
		a.optional("layer "+key, value, field(p, name), "points")
	}
	flags := append(slices.Clone(p.Blocks), p.Flags...)
	provisional := slices.ContainsFunc(flags, func(s string) bool { return named(s, "Provisional", "Provisional score") })
	a.check("provisional flag", want.Provisional, strconv.FormatBool(provisional), provisional == want.Provisional)
	for _, reason := range want.Reasons {
		a.check("provisional reason", reason, p.Text, contains(p.Text, strings.ReplaceAll(reason, "_", " ")) || contains(p.Text, reason))
	}
	process, err := n.region(ctx, "Build process", "Process figures", "Agent usage")
	if err != nil {
		return err
	}
	if len(process.Fields) == 0 {
		process = p
	}
	a.number("build time", r.Times.Wall, field(process, "Build time (s)", "Build time", "Wall time"), "seconds")
	a.optional("first working time", r.Times.First, field(process, "First working (s)", "First working"), "seconds")
	a.number("cost", r.Usage.Cost, field(process, "Cost", "Cost (USD)"), "usd")
	a.number("turns", float64(r.Usage.Turns), field(process, "Turns", "Model turns"), "exact")
	a.number("compactions", float64(r.Usage.Compactions), field(process, "Compactions"), "exact")
	a.number("fallback turns", float64(r.Usage.Fallback), field(process, "Fallback turns"), "exact")
	a.optional("energy", r.Usage.Energy, field(process, "Energy (kWh)", "Energy"), "")
	for key, count := range r.Usage.Tokens {
		label := strings.ReplaceAll(key, "_", " ") + " tokens"
		a.number("tokens "+key, float64(count), field(process, label), "tokens")
	}
	if r.Artifacts.Video != nil {
		a.check("run video", r.Artifacts.Video.Path, strings.Join(videoSources(p), " "), slices.ContainsFunc(videoSources(p), func(src string) bool {
			return n.mediaMatches(ctx, src, r, r.Artifacts.Video.Path)
		}))
	}
	for _, item := range r.Artifacts.Frames {
		a.check("time-lapse frame", item.Path, "", n.hasArtifact(ctx, p, r, item.Path, "Snapshot", "Frame", "Time-lapse"))
	}
	if r.Artifacts.Replay != "" {
		a.check("session replay", r.Artifacts.Replay, "", n.hasArtifact(ctx, p, r, r.Artifacts.Replay, "Replay", "Session"))
	}
	return nil
}

func (n *navigator) hasArtifact(ctx context.Context, p page, r fixtureRun, artifact string, labels ...string) bool {
	for _, m := range p.Media {
		if slices.ContainsFunc(labels, func(label string) bool { return contains(m.Name, label) }) && n.mediaMatches(ctx, m.URL, r, artifact) {
			return true
		}
	}
	for _, e := range p.Elements {
		if e.Role == "link" && slices.ContainsFunc(labels, func(label string) bool { return contains(e.Name, label) }) && n.mediaMatches(ctx, e.Href, r, artifact) {
			return true
		}
	}
	return false
}

func systemID(d *fixtureData, display string) string {
	var id string
	for key, name := range d.Names {
		if named(display, name, key) {
			if id != "" {
				return ""
			}
			id = key
		}
	}
	return id
}

func (n *navigator) bt(ctx context.Context, d *fixtureData, c navigationCase, a *assertions) error {
	if _, err := n.open(ctx, "arena"); err != nil {
		return err
	}
	labels := []string{"Rating scope"}
	p, err := n.snapshot(ctx)
	if err != nil {
		return err
	}
	if len(candidates(p, "combobox", labels...)) == 0 {
		labels = taskFilter
	}
	if err := n.selectOption(ctx, labels, []string{d.Tasks[c.Task].Title, c.Task}); err != nil {
		return err
	}
	p, err = n.snapshot(ctx)
	if err != nil {
		return err
	}
	rankRange := []string{"Rank range", "Rank interval"}
	table, ok := matchingTable(p, systemsColumn, ratingColumn, intervalColumn, rankRange)
	if !ok {
		n.observations = append(n.observations, p.Tables)
		return missing("arena rating table is absent or incomplete")
	}
	ref := d.Reference.Arena.Systems[c.Task]
	var ids []string
	for _, row := range table.Rows {
		id := systemID(d, cellText(row, column(table, systemsColumn...)))
		ids = append(ids, id)
		want, ok := ref.Ratings[id]
		if !ok {
			continue
		}
		a.number("arena rating "+id, want.Rating, cellText(row, column(table, ratingColumn...)), "points")
		a.interval("arena confidence "+id, want.Interval, cellText(row, column(table, intervalColumn...)), "points")
		if len(want.Ranks) != 2 {
			return uncertain("reference rank range unavailable")
		}
		a.interval("arena rank range "+id, []float64{float64(want.Ranks[0]), float64(want.Ranks[1])}, cellText(row, column(table, rankRange...)), "exact")
	}
	a.check("ordered arena systems", ref.Order, strings.Join(ids, ", "), slices.Equal(ids, ref.Order))
	return nil
}

func (n *navigator) pareto(ctx context.Context, d *fixtureData, c navigationCase, a *assertions) error {
	p, err := n.chart(ctx, d, c)
	if err != nil {
		return err
	}
	header, unit := []string{"Cost (USD)", "Cost"}, "usd"
	switch c.Axis {
	case "wall_s":
		header, unit = []string{"Time (seconds)", "Time (s)", "Time"}, "seconds"
	case "output_tokens":
		header, unit = []string{"Output tokens", "Tokens"}, "tokens"
	}
	frontier := []string{"On frontier", "Frontier", "Pareto", "Pareto frontier"}
	t, ok := matchingTable(p, systemsColumn, header, scoreColumn, frontier)
	if !ok {
		t, ok = accessibleFrontier(p, d, header[0])
		if !ok {
			n.observations = append(n.observations, p)
			return uncertain("frontier membership and point coordinates could not be identified in the rendered chart")
		}
	}
	want := d.Reference.Pareto.Systems[c.Task][c.Axis]
	var front, points []string
	var links []element
	for _, row := range t.Rows {
		i := column(t, systemsColumn...)
		id := systemID(d, cellText(row, i))
		points = append(points, id)
		group, exists := d.Reference.Systems[c.Task][id]
		attested := cellText(row, column(t, frontier...))
		onFront := named(attested, "Yes", "On frontier", "True")
		a.check("explicit frontier membership", true, attested, onFront || named(attested, "No", "Off frontier", "False", "—"))
		if onFront {
			front = append(front, id)
		}
		if !exists {
			continue
		}
		x := group.Cost
		if c.Axis == "wall_s" {
			x = group.Time
		} else if c.Axis == "output_tokens" {
			x = group.Tokens
		}
		a.optional("point horizontal coordinate "+id, x, cellText(row, column(t, header...)), unit)
		a.number("point score "+id, group.Score.Mean, cellText(row, column(t, scoreColumn...)), "points")
		if i >= 0 && i < len(row) && len(row[i].Links) == 1 {
			links = append(links, element{Href: row[i].Links[0], Role: "link", Name: d.Names[id], Text: id})
		}
	}
	a.check("frontier membership", want, strings.Join(front, ", "), sameMembers(want, front))
	a.check("displayed chart system membership", d.Reference.Leaderboard[c.Task], strings.Join(points, ", "), sameMembers(d.Reference.Leaderboard[c.Task], points))
	// Follow the rendered element, resolving its destination again after back navigation.
	for _, link := range links {
		current, err := n.snapshot(ctx)
		if err != nil {
			return err
		}
		var found element
		for _, e := range current.Elements {
			if e.Role == "link" && e.Href == link.Href && (named(e.Name, link.Name) || contains(e.Name, link.Name+" ·")) {
				found = e
				if contains(e.Name, "lmark") {
					break
				}
			}
		}
		if found.Href == "" {
			return missing("chart point has no reachable system link")
		}
		target, err := n.follow(ctx, found)
		if err != nil {
			return err
		}
		a.check("chart system destination "+link.Text, link.Name, target.URL, contains(target.Text, link.Name))
		if err := n.browser.Back(ctx); err != nil {
			return err
		}
		if _, err := n.wait(ctx, "return to selected chart", func(p page) bool { return p.URL == current.URL && p.Ready == "complete" }); err != nil {
			return err
		}
		if c.Task != "" {
			if err := n.chooseTask(ctx, d, c.Task); err != nil {
				return err
			}
		}
		if err := n.chooseChartAxis(ctx, c.Axis); err != nil {
			return err
		}
	}
	a.check("chart points link to systems", len(points), strconv.Itoa(len(links)), len(links) == len(points))
	return nil
}

// A chart may publish coordinates and frontier membership in its visible
// labels or accessible point names. The same assertions apply to table cells.
func accessibleFrontier(p page, d *fixtureData, axis string) (observedTable, bool) {
	t := observedTable{Headers: []string{"System", axis, "lmark", "On frontier"}}
	for _, e := range p.Elements {
		if e.Role != "link" || !e.Chart {
			continue
		}
		parts := strings.Split(e.Name, " · ")
		if len(parts) != 4 || systemID(d, parts[0]) == "" {
			continue
		}
		t.Rows = append(t.Rows, []cell{{Text: parts[0], Links: []string{e.Href}}, {Text: parts[1]}, {Text: parts[2]}, {Text: parts[3]}})
	}
	return t, len(t.Rows) > 0
}

func sameMembers(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func orderedBoard(p page, d *fixtureData) ([]string, map[string]string) {
	var order []string
	href := map[string]string{}
	for _, e := range p.Elements {
		if e.Role != "link" || e.Parent == "navigation" {
			continue
		}
		id := systemID(d, e.Name)
		if id == "" || href[id] != "" {
			continue
		}
		order = append(order, id)
		href[id] = e.Href
	}
	return order, href
}

func (n *navigator) distribution(ctx context.Context, d *fixtureData, c navigationCase, a *assertions) error {
	p, err := n.open(ctx, "leaderboard")
	if err != nil {
		return err
	}
	order, link := orderedBoard(p, d)
	overall := d.Reference.Leaderboard["overall"]
	var unranked []string
	for _, id := range order {
		if !slices.Contains(overall, id) {
			unranked = append(unranked, id)
		}
	}
	a.check("overall leaderboard ranking", overall, strings.Join(order, ", "), len(order) >= len(overall) && slices.Equal(order[:min(len(order), len(overall))], overall))
	var expectedUnranked []string
	for id, want := range d.Reference.Overall {
		if !slices.Contains(overall, id) {
			expectedUnranked = append(expectedUnranked, id)
		}
		var displayed string
		var fields map[string][]string
		for _, entry := range p.Items {
			if link[id] != "" && slices.Contains(entry.Links, link[id]) {
				displayed = entry.Text
				fields = entry.Fields
				break
			}
		}
		for _, task := range want.Missing {
			a.check("overall missing task "+id, task, displayed, contains(displayed, task) || contains(displayed, d.Tasks[task].Title))
		}
		if want.Score != nil {
			if t, ok := matchingTable(p, systemsColumn, scoreColumn, rankColumn); ok {
				for _, row := range t.Rows {
					if !contains(cellText(row, column(t, systemsColumn...)), d.Names[id]) {
						continue
					}
					raw := strings.Split(cellText(row, column(t, scoreColumn...)), " · ")[0]
					a.optional("overall score "+id, want.Score, raw, "points")
					a.interval("overall confidence "+id, want.Interval, cellText(row, column(t, intervalColumn...)), "points")
				}
			} else if displayed != "" {
				alternate := regexp.MustCompile(`(?i)(?:rank\s+\d+\s*·\s*)?([\d,.]+)\s+lmark`)
				parts := alternate.FindStringSubmatch(displayed)
				raw := ""
				if len(parts) == 2 {
					raw = parts[1]
				}
				a.optional("overall score "+id, want.Score, raw, "points")
				a.interval("overall confidence "+id, want.Interval, field(page{Fields: fields}, intervalColumn...), "points")
			}
		}
	}
	a.check("overall unranked systems", expectedUnranked, strings.Join(unranked, ", "), sameMembers(expectedUnranked, unranked))
	if err := n.chooseTask(ctx, d, c.Task); err != nil {
		return err
	}
	p, err = n.snapshot(ctx)
	if err != nil {
		return err
	}
	order, _ = orderedBoard(p, d)
	a.check("per-task leaderboard order", d.Reference.Leaderboard[c.Task], strings.Join(order, ", "), slices.Equal(order, d.Reference.Leaderboard[c.Task]))
	e, err := n.findMatching(ctx, "link", func(p page) []element { return systemLinks(p, d.Names[c.System], c.System) })
	if err != nil {
		return err
	}
	p, err = n.follow(ctx, e)
	if err != nil {
		return err
	}
	want := d.Reference.Systems[c.Task][c.System]
	region, err := n.region(ctx, d.Tasks[c.Task].Title, c.Task)
	if err != nil {
		return err
	}
	a.number("system run count", float64(want.N), field(region, "Runs", "Run count"), "exact")
	a.number("system gate passes", float64(want.Passed), field(region, "Gate passes", "Passed"), "exact")
	a.number("system mean", want.Score.Mean, field(region, "Mean lmark", "Mean", "Average"), "points")
	a.number("system best", want.Score.Best, field(region, "Best lmark", "Best"), "points")
	a.interval("system interval", want.Score.Interval, field(region, intervalColumn...), "points")
	a.number("system task rank", float64(slices.Index(d.Reference.Leaderboard[c.Task], c.System)+1), field(region, rankColumn...), "exact")
	for _, id := range want.Runs {
		r := d.Runs[id]
		link, err := n.findMatching(ctx, "link", func(p page) []element { return runLinks(p, r) })
		if err != nil {
			return err
		}
		run, err := n.followWhen(ctx, link, func(p page) bool { return identifiesFixtureRun(p, r) })
		if err != nil {
			return err
		}
		checkPeers(run, d, want.Runs, id, a)
		if err := n.browser.Back(ctx); err != nil {
			return err
		}
		if _, err := n.wait(ctx, "return to system runs", func(q page) bool {
			return q.URL == p.URL && q.Ready == "complete" && len(runLinks(q, r)) > 0
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkPeers(p page, d *fixtureData, runs []string, selected string, a *assertions) {
	var scores []float64
	for _, id := range runs {
		if id != selected {
			scores = append(scores, float64(d.Reference.Runs[id].Lmark))
		}
	}
	if len(scores) == 0 {
		a.check("empty peer histogram", true, p.Text, contains(p.Text, "No other runs") || contains(p.Text, "No peers"))
		return
	}
	var total float64
	for _, v := range scores {
		total += v
	}
	a.number("peer average", total/float64(len(scores)), field(p, "Peer mean lmark", "Peer average"), "points")
	a.number("peer best", slices.Max(scores), field(p, "Peer best lmark", "Peer best"), "points")
	var bins [][]string
	for _, item := range p.Items {
		if v := binPattern.FindStringSubmatch(item.Text); v != nil {
			bins = append(bins, v)
		}
	}
	a.check("peer histogram bins displayed", true, "", len(bins) > 0)
	coverage := make([]int, len(scores))
	for _, m := range bins {
		low, err1 := strconv.ParseFloat(m[1], 64)
		high, err2 := strconv.ParseFloat(m[4], 64)
		count := 0
		for i, v := range scores {
			if (v > low || v == low && m[2] != "<") && (v < high || v == high && m[3] != "<") {
				coverage[i]++
				count++
			}
		}
		a.check("histogram bin boundaries", true, m[0], err1 == nil && err2 == nil && low <= high)
		a.number("histogram bin count", float64(count), m[5], "exact")
	}
	a.check("histogram covers each same-system peer exactly once", len(scores), "", !slices.ContainsFunc(coverage, func(i int) bool { return i != 1 }))
}
