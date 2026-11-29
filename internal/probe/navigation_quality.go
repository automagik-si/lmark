package probe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (n *navigator) offline(ctx context.Context, d *fixtureData, c navigationCase, actions flowActions, a *assertions) error {
	p, err := n.primary(ctx, d, c, actions, true)
	if err != nil {
		return err
	}
	a.check("surface content", true, p.URL, p.Text != "")
	start := time.Now()
	budget, cancel := context.WithTimeout(ctx, observationLimit)
	resources, err := n.browser.Resources(budget)
	cancel()
	n.observations = append(n.observations, resources)
	n.steps = append(n.steps, step{Action: "complete local resource responses", Seconds: time.Since(start).Seconds(), TimedOut: err == context.DeadlineExceeded})
	if err != nil {
		evidence, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err != context.DeadlineExceeded || ctx.Err() != nil || !n.browser.Healthy(evidence) || n.browser.Screenshot(evidence) != nil {
			return uncertain("local resource observer lost browser evidence")
		}
		return missing("requested local resource did not respond")
	}
	a.check("local resource responses", 0, "", resources.Failed == 0)
	if c.Surface == "tasks" {
		want := d.Reference.Tasks[c.Task]
		a.number("task failure rate", want.FailureRate, field(p, "Failure rate", "Gate failure rate"), "percent")
		var ids []string
		for id, r := range d.Runs {
			if r.Task == c.Task {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		listed := listedTaskRuns(p, d, ids)
		a.check("task run list", ids, strings.Join(listed, ", "), sameMembers(ids, listed))
	}
	for _, m := range p.Media {
		a.check("local media resource", true, m.URL, !m.Failed)
	}
	if c.Surface == "run" {
		r := d.Runs[c.Run]
		if r.Artifacts.Video != nil {
			a.check("drill-down video", true, p.URL, len(videoSources(p)) > 0 && n.mediaMatches(ctx, videoSources(p)[0], r, r.Artifacts.Video.Path))
		}
	}
	return nil
}

func listedTaskRuns(p page, d *fixtureData, ids []string) []string {
	var listed []string
	for _, id := range ids {
		destinations := map[string]bool{}
		for _, e := range runLinks(p, d.Runs[id]) {
			if e.Parent == "main" && e.Href != "" && !destinations[e.Href] {
				destinations[e.Href] = true
				listed = append(listed, id)
			}
		}
	}
	return listed
}

func (n *navigator) layout(ctx context.Context, d *fixtureData, c navigationCase, a *assertions) error {
	p, err := n.primary(ctx, d, c, flowActions{}, false)
	if err != nil {
		return err
	}
	n.reached = strings.TrimSpace(p.Text) != ""
	a.check("surface content", true, p.URL, p.Text != "")
	a.check("document scroll width", p.Width+1, "", p.ScrollWidth <= p.Width+1)
	n.observations = append(n.observations, map[string]int{"viewport_width": p.Width, "scroll_width": p.ScrollWidth})
	if err := n.browser.Screenshot(ctx); err != nil {
		return err
	}
	var controls []element
	for _, e := range p.Elements {
		if e.Parent != "main" || e.Disabled {
			continue
		}
		primary := e.Role == "combobox" || e.Role == "slider" || e.Role == "button" || e.Role == "textbox"
		if e.Role == "link" {
			switch c.Surface {
			case "run":
				primary = contains(e.Name, "session replay") || contains(e.Name, "task details")
			case "methodology":
				primary = false
			case "charts":
				primary = contains(e.Name, "lmark")
			case "tasks":
				primary = containsRunFromTask(d, c.Task, e)
			}
		}
		if primary {
			controls = append(controls, e)
		}
	}
	if c.Surface != "methodology" && len(controls) == 0 {
		return missing("surface has no observable primary controls")
	}
	for _, e := range controls {
		box, err := n.bounds(ctx, e)
		if err != nil {
			return err
		}
		n.observations = append(n.observations, box, e)
		a.check("control reachable", true, e.Name, box.Clear)
	}
	if len(controls) > 0 {
		return n.browser.Screenshot(ctx)
	}
	return nil
}

func containsRunFromTask(d *fixtureData, task string, e element) bool {
	for id, r := range d.Runs {
		if r.Task == task && (named(e.Name, id) || linkNamesRun(e.Href, id)) {
			return true
		}
	}
	return false
}

const axeVersion = "4.10.3"
const axeDigest = "sha256:880970c081707360e64f34cea25ff91892f5bc95675b0776925b9709dd8a68bb"
const axeAsset = "assets/axe-core-4.10.3.min.js"

const contrastMeasure = `
;(async()=> {
	const result=await axe.run(document,{runOnly:{type:"rule",values:["color-contrast"]}});
	const nodes=parts=>parts.flatMap(rule=>rule.nodes.map(n=>({target:n.target,summary:n.failureSummary,checks:n.any.map(c=>c.data)})));
	return {version:axe.version,violations:nodes(result.violations),incomplete:nodes(result.incomplete)};
})()
`

func (n *navigator) contrast(ctx context.Context, d *fixtureData, c navigationCase, axe string, a *assertions) error {
	if axe == "" {
		return uncertain("pinned axe-core asset unavailable")
	}
	p, err := n.primary(ctx, d, c, flowActions{}, false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(p.Text) == "" {
		return missing("surface has no visible text")
	}
	var result struct {
		Version    string
		Violations []map[string]any
		Incomplete []contrastNode
	}
	budget, cancel := context.WithTimeout(ctx, actionLimit)
	defer cancel()
	if err := n.browser.Evaluate(budget, axe+contrastMeasure, &result); err != nil {
		return err
	}
	n.observations = append(n.observations, result)
	if result.Version != axeVersion {
		return uncertain("axe-core runtime does not match the pinned version")
	}
	a.check("axe color contrast violation count", 0, "", len(result.Violations) == 0)
	unresolved := false
	for _, item := range result.Incomplete {
		sample, ok := n.svgContrast(budget, item)
		if !ok {
			unresolved = true
			continue
		}
		n.observations = append(n.observations, sample)
		a.check("resolved SVG text contrast", sample.Threshold, fmt.Sprintf("%.4f:1", sample.Ratio), sample.Ratio >= sample.Threshold)
	}
	if unresolved {
		for _, check := range *a {
			if !check.Pass {
				return nil
			}
		}
		return uncertain("axe left unresolved contrast nodes")
	}
	return nil
}
