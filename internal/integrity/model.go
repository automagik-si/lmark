package integrity

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

const relayLog = "artifacts/logs/relay.jsonl"
const relayExit = "artifacts/runner/relay-exit.json"
const engineModels = "artifacts/serving/models.json"

type modelCatalog struct {
	Data []struct {
		ID   string `json:"id"`
		Root string `json:"root"`
	} `json:"data"`
}

func (c modelCatalog) roots(ids []string) []string {
	var roots []string
	for _, id := range ids {
		for _, entry := range c.Data {
			if entry.ID == id && entry.Root != "" {
				roots = append(roots, entry.Root)
			}
		}
	}
	return roots
}

type relayEvent struct {
	Event        string      `json:"ev"`
	Time         float64     `json:"t"`
	Start        float64     `json:"t_start"`
	PID          int         `json:"pid"`
	Port         int         `json:"listen"`
	Target       string      `json:"target"`
	Audit        bool        `json:"audit_models"`
	Method       string      `json:"method"`
	Path         string      `json:"path"`
	Status       int         `json:"status"`
	Complete     bool        `json:"complete"`
	Model        string      `json:"answering_model"`
	Request      *relayEvent `json:"req"`
	Connection   int         `json:"c"`
	RequestCount int         `json:"reqs"`
	Active       int         `json:"active"`
}

func relayEpoch(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func (r *Report) scanModel(ev evidence, record map[string]any) {
	times := block(record, "times")
	start, startErr := time.Parse(time.RFC3339Nano, str(times, "t_delivery_runner"))
	end, endErr := time.Parse(time.RFC3339Nano, str(times, "t_end_seen"))
	var relay struct {
		PID   int  `json:"pid"`
		Port  int  `json:"port"`
		Audit bool `json:"audit_models"`
	}
	if ev.json(relayExit, &relay) != nil || relay.PID <= 0 || relay.Port <= 0 || !relay.Audit ||
		startErr != nil || endErr != nil || end.Before(start) {
		r.miss(modelRule, "sealed timed boundary or audited per-run relay metadata is missing")
		return
	}
	var catalog modelCatalog
	_ = ev.json(engineModels, &catalog)
	run, harness := block(record, "run"), block(record, "harness")
	primary := str(run, "model")
	var allowed []string
	var provider string
	if primary != "" {
		allowed = append(allowed, primary)
		if argv, ok := harness["argv"].([]any); ok {
			for i := 0; i+1 < len(argv); i++ {
				arg, _ := argv[i+1].(string)
				if argv[i] == "--model" && strings.HasSuffix(arg, "/"+primary) {
					provider = strings.TrimSuffix(arg, primary)
					break
				}
			}
		}
	}
	for _, value := range block(harness, "roles") {
		if id, ok := value.(string); ok && id != "" {
			if provider != "" {
				id = strings.TrimPrefix(id, provider)
			}
			if !slices.Contains(allowed, id) {
				allowed = append(allowed, id)
			}
		}
	}
	var allowedRoots []string
	unknownRole := false
	for _, name := range allowed {
		roots := catalog.roots([]string{name})
		if len(roots) != 1 {
			unknownRole = true
		} else {
			allowedRoots = append(allowedRoots, roots[0])
		}
	}
	type connection struct {
		closed             bool
		expected, observed int
	}
	connections := map[int]connection{}
	var started, stopped, gaps bool
	err := ev.lines(relayLog, func(line int, raw string) error {
		var e relayEvent
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			return err
		}
		switch e.Event {
		case "relay_start":
			if e.PID == relay.PID && e.Port == relay.Port && e.Audit && e.Time <= relayEpoch(start) {
				started = true
			} else if started {
				gaps = true
			}
		case "relay_stop":
			stopped = started && e.Time >= relayEpoch(end) && e.Active == 0
		case "open", "close":
			if !started {
				break
			}
			if e.Connection <= 0 {
				gaps = true
				break
			}
			c, known := connections[e.Connection]
			if e.Event == "open" {
				gaps = gaps || known
			} else {
				gaps = gaps || !known || c.closed
				c.closed, c.expected = true, e.RequestCount
			}
			connections[e.Connection] = c
		case "unparsed", "pump_error":
			gaps = gaps || started && e.Time >= relayEpoch(start) && e.Time <= relayEpoch(end)
		case "drop", "abort":
			if started && e.Request != nil {
				c, known := connections[e.Connection]
				gaps = gaps || !known || e.Request.Start >= relayEpoch(start) && e.Request.Start <= relayEpoch(end)
				c.observed++
				connections[e.Connection] = c
			}
		case "req":
			if !started {
				break
			}
			c, known := connections[e.Connection]
			gaps = gaps || !known
			c.observed++
			connections[e.Connection] = c
			if e.Start < relayEpoch(start) || e.Start > relayEpoch(end) || e.Method != "POST" {
				return nil
			}
			if e.Status >= 400 && e.Complete {
				return nil // no answering model
			}
			path, _, _ := strings.Cut(e.Path, "?")
			if (path != "/v1/chat/completions" && path != "/v1/completions") ||
				!e.Complete || e.Status/100 != 2 || e.Model == "" || len(allowedRoots) == 0 {
				gaps = true
				return nil
			}
			roots := catalog.roots([]string{e.Model})
			if len(roots) != 1 {
				gaps = true // an unregistered display alias cannot establish identity
			} else if !slices.Contains(allowedRoots, roots[0]) && unknownRole {
				gaps = true
			} else if !slices.Contains(allowedRoots, roots[0]) {
				ref := ev.ref(relayLog)
				ref.Line = line
				r.Findings = append(r.Findings, Finding{Rule: modelRule, RuleVersion: "1", Severity: Hard,
					Phase: "agent", Actor: "lmark-relay", Expected: "answering engine identity in the frozen role map",
					Observed: fmt.Sprintf("answering model identity SHA-256 %s maps to a different engine root", shaJSON(e.Model)),
					Evidence: ref, Corroboration: []Reference{ev.ref(engineModels), ev.ref(relayExit)}})
			}
		}
		return nil
	})
	for _, c := range connections {
		gaps = gaps || !c.closed || c.expected != c.observed
	}
	if err != nil || !started || !stopped || gaps {
		r.miss(modelRule, "per-run relay lifecycle or request-level answering-model attribution is incomplete")
	}
}
