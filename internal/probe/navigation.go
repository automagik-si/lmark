package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"automagik.si/lmark/internal/gate"
)

const navigationVersion = "navigation/1"
const actionLimit = 120 * time.Second
const observationLimit = 8 * time.Second

var surfaceNames = map[string][]string{
	"leaderboard": {"leaderboard", "rankings"},
	"charts":      {"charts", "pareto charts", "pareto", "explore charts"},
	"compare":     {"compare", "compare runs"},
	"tasks":       {"tasks", "benchmarks"},
	"arena":       {"arena", "voting"},
	"methodology": {"methodology", "scoring methodology", "scoring guide", "how scores are calculated", "how lmark scores a run"},
}
var surfaces = []string{"leaderboard", "charts", "run", "compare", "tasks", "arena", "methodology"}

type element struct {
	Index                                 int
	Role, Name, Text, Href, Parent, Value string
	Options, OptionValues                 []string
	Selected, TabIndex                    int
	Disabled, Focused, FocusVisible       bool
	Chart                                 bool
}
type cell struct {
	Text   string
	Links  []string
	Fields map[string][]string
}
type observedTable struct {
	Name    string
	Headers []string
	Rows    [][]cell
}
type media struct {
	Role, Name, Label, URL string
	Loaded, Failed         bool
	Time                   float64
}
type page struct {
	URL, Text, Ready   string
	Width, ScrollWidth int
	Elements           []element
	Tables             []observedTable
	Fields             map[string][]string
	Media              []media
	Blocks, Flags      []string
	Items              []cell
}
type step struct {
	Action   string  `json:"action"`
	Seconds  float64 `json:"seconds"`
	TimedOut bool    `json:"timed_out,omitempty"`
}
type bounds struct {
	X, Y, Width, Height float64
	Clear               bool
}
type navigator struct {
	browser      *gate.Browser
	steps        []step
	observations []any
	keyboard     bool
	resources    map[string]string
	reached      bool
}

type problem struct{ outcome, reason string }

func (p problem) Error() string     { return p.reason }
func missing(reason string) error   { return problem{"fail", reason} }
func uncertain(reason string) error { return problem{"unverified", reason} }

func normalized(s string) string {
	s = strings.ReplaceAll(s, "–", "-")
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
func named(name string, wanted ...string) bool {
	for _, n := range wanted {
		if normalized(name) == normalized(n) {
			return true
		}
	}
	return false
}
func contains(s, part string) bool {
	return part != "" && strings.Contains(normalized(s), normalized(part))
}

func (n *navigator) snapshot(ctx context.Context) (page, error) {
	var view page
	err := n.browser.Evaluate(ctx, semanticPage, &view)
	return view, err
}

func (n *navigator) wait(ctx context.Context, action string, match func(page) bool) (page, error) {
	return n.waitFor(ctx, observationLimit, action, match)
}

func (n *navigator) waitFor(ctx context.Context, limit time.Duration, action string, match func(page) bool) (page, error) {
	start := time.Now()
	wait, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var last page
	lastOK := false
	for {
		p, err := n.snapshot(wait)
		if err == nil {
			last, lastOK = p, true
			if match(p) {
				n.steps = append(n.steps, step{Action: action, Seconds: time.Since(start).Seconds()})
				return p, nil
			}
		}
		select {
		case <-n.browser.Closed():
			return last, uncertain("browser driver disconnected")
		case <-wait.Done():
			n.steps = append(n.steps, step{Action: action, Seconds: time.Since(start).Seconds(), TimedOut: true})
			evidence, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			n.observations = append(n.observations, last)
			if !lastOK || !n.browser.Healthy(evidence) || n.browser.Screenshot(evidence) != nil || ctx.Err() != nil {
				return last, uncertain("browser observation unavailable at the action deadline")
			}
			return last, missing("required UI observation did not appear")
		case <-n.browser.Changes():
		}
	}
}

func candidates(p page, role string, names ...string) []element {
	var matches []element
	for _, e := range p.Elements {
		if (role == "" || e.Role == role) && named(e.Name, names...) {
			matches = append(matches, e)
		}
	}
	return matches
}

func (n *navigator) find(ctx context.Context, role string, names ...string) (element, error) {
	return n.findMatching(ctx, role, func(p page) []element { return candidates(p, role, names...) })
}

func (n *navigator) findMatching(ctx context.Context, role string, candidatesFor func(page) []element) (element, error) {
	var matches []element
	p, err := n.wait(ctx, "find "+role, func(p page) bool {
		matches = candidatesFor(p)
		return len(matches) != 0
	})
	if err != nil {
		return element{}, err
	}
	if len(matches) > 1 {
		n.observations = append(n.observations, matches)
		// A repeated link is unambiguous when every copy goes to the same destination.
		for _, m := range matches[1:] {
			if m.Href == "" || m.Href != matches[0].Href {
				n.observations = append(n.observations, p)
				return element{}, uncertain("multiple distinct controls have the requested accessible name")
			}
		}
	}
	return matches[0], nil
}

func (n *navigator) key(ctx context.Context, key string) error {
	code, virtual, input := key, 0, ""
	switch key {
	case "Tab":
		virtual = 9
	case "Enter":
		virtual, input = 13, "\r"
	case " ":
		code, virtual, input = "Space", 32, " "
	case "ArrowDown":
		virtual = 40
	case "ArrowUp":
		virtual = 38
	case "ArrowRight":
		virtual = 39
	case "ArrowLeft":
		virtual = 37
	case "Home":
		virtual = 36
	default:
		return errors.New("unsupported keyboard input")
	}
	return n.browser.Key(ctx, key, code, virtual, input)
}

func (n *navigator) focus(ctx context.Context, target element) error {
	start := time.Now()
	action, cancel := context.WithTimeout(ctx, actionLimit)
	defer cancel()
	seen := map[int]bool{}
	for {
		p, err := n.snapshot(action)
		if err != nil {
			return err
		}
		for _, e := range p.Elements {
			if !e.Focused {
				continue
			}
			if seen[e.Index] {
				return missing("keyboard focus cycled before reaching the required control")
			}
			seen[e.Index] = true
			atTarget := e.Role == target.Role && named(e.Name, target.Name) && (target.Href == "" || e.Href == target.Href)
			if n.keyboard && requiresFocusIndicator(e, atTarget) && !e.FocusVisible {
				n.observations = append(n.observations, e)
				return missing("interactive keyboard step lacked a visible focus indicator")
			}
			if atTarget {
				n.observations = append(n.observations, e)
				n.steps = append(n.steps, step{Action: "keyboard focus", Seconds: time.Since(start).Seconds()})
				return nil
			}
			break
		}
		if err := n.key(action, "Tab"); err != nil {
			return err
		}
	}
}

// A programmatic focus anchor such as main[tabindex="-1"] can orient the
// next Tab after client-side navigation. The reachable stops and required
// control still need a visible indicator.
func requiresFocusIndicator(focused element, atTarget bool) bool {
	return atTarget || focused.TabIndex >= 0
}

func (n *navigator) activate(ctx context.Context, e element) error {
	if e.Disabled {
		return missing("required control was disabled")
	}
	if n.keyboard {
		if err := n.focus(ctx, e); err != nil {
			return err
		}
		return n.key(ctx, "Enter")
	}
	start := time.Now()
	action, cancel := context.WithTimeout(ctx, actionLimit)
	defer cancel()
	box, err := n.bounds(action, e)
	if err != nil {
		return err
	}
	n.observations = append(n.observations, box, e)
	if !box.Clear {
		if err := n.browser.Screenshot(action); err != nil {
			return err
		}
		return missing("required control is outside the viewport or covered")
	}
	if err := n.browser.Click(action, box.X, box.Y); err != nil {
		return err
	}
	n.steps = append(n.steps, step{Action: "activate " + e.Role, Seconds: time.Since(start).Seconds()})
	return nil
}

func (n *navigator) follow(ctx context.Context, e element) (page, error) {
	return n.followWhen(ctx, e, func(page) bool { return true })
}

func (n *navigator) followWhen(ctx context.Context, e element, ready func(page) bool) (page, error) {
	if !strings.HasPrefix(e.Href, n.browser.Origin+"/") {
		return page{}, missing("required destination was not local to the served viewer")
	}
	before, err := n.snapshot(ctx)
	if err != nil {
		return page{}, err
	}
	if err := n.activate(ctx, e); err != nil {
		return page{}, err
	}
	return n.wait(ctx, "reach link destination", func(p page) bool {
		return p.URL == e.Href && p.Ready == "complete" && strings.TrimSpace(p.Text) != "" &&
			(p.URL == before.URL || p.Text != before.Text) && ready(p)
	})
}

func (n *navigator) open(ctx context.Context, surface string) (page, error) {
	names := surfaceNames[surface]
	if surface == "leaderboard" {
		p, err := n.wait(ctx, "locate leaderboard entry or link", func(p page) bool {
			return len(candidates(p, "heading", names...)) != 0 || len(candidates(p, "link", names...)) != 0
		})
		if err != nil || len(candidates(p, "heading", names...)) != 0 {
			return p, err
		}
	}
	e, err := n.find(ctx, "link", names...)
	if err != nil {
		return page{}, err
	}
	return n.followWhen(ctx, e, func(p page) bool {
		for _, element := range p.Elements {
			if element.Role == "heading" && element.Parent == "main" &&
				(named(element.Name, names...) || contains(element.Name, e.Name)) {
				return true
			}
		}
		return false
	})
}

func (n *navigator) selectOption(ctx context.Context, label []string, choices []string) error {
	e, err := n.find(ctx, "combobox", label...)
	if err != nil {
		return err
	}
	index, err := matchingOption(e, choices)
	if err != nil {
		return err
	}
	if index == -1 {
		return missing("required labeled select option is absent")
	}
	if err := n.focus(ctx, e); err != nil {
		return err
	}
	action, cancel := context.WithTimeout(ctx, actionLimit)
	defer cancel()
	delta := index - e.Selected
	key := "ArrowDown"
	if delta < 0 {
		key, delta = "ArrowUp", -delta
	}
	for range delta {
		if err := n.key(action, key); err != nil {
			return err
		}
	}
	_, err = n.wait(ctx, "observe selected option", func(p page) bool {
		for _, current := range candidates(p, "combobox", label...) {
			if current.Selected >= 0 && current.Selected < len(current.Options) && optionMatches(current, current.Selected, choices) {
				n.observations = append(n.observations, current)
				return true
			}
		}
		return false
	})
	return err
}

func optionMatches(e element, index int, choices []string) bool {
	return named(e.Options[index], choices...) ||
		index < len(e.OptionValues) && named(e.OptionValues[index], choices...)
}

func matchingOption(e element, choices []string) (int, error) {
	index := -1
	for i := range e.Options {
		if optionMatches(e, i, choices) {
			if index != -1 {
				return -1, uncertain("multiple select options match the requested entity")
			}
			index = i
		}
	}
	return index, nil
}

func (n *navigator) region(ctx context.Context, names ...string) (page, error) {
	raw, _ := json.Marshal(names)
	var p page
	err := n.browser.Evaluate(ctx, fmt.Sprintf(semanticRegion, raw), &p)
	return p, err
}

func (n *navigator) bounds(ctx context.Context, e element) (bounds, error) {
	return n.hitPoint(ctx, e, "[.5,.25,.75]")
}

func (n *navigator) hitPoint(ctx context.Context, e element, horizontal string) (bounds, error) {
	var box bounds
	value, _ := json.Marshal(e)
	err := n.browser.Evaluate(ctx, fmt.Sprintf(interactionPoint, value, horizontal), &box)
	return box, err
}
