package stability

import (
	"time"

	"automagik.si/lmark/internal/telemetry"
	"automagik.si/lmark/internal/verdict"
)

// GapObservation reports the timed interval and the boundary evidence used to
// decide it. The snapshot times delimit the actual counter comparison.
type GapObservation struct {
	Gap
	Source          string     `json:"source"`
	PreviousRun     string     `json:"previous_run,omitempty"`
	EndSnapshot     string     `json:"previous_end_snapshot,omitempty"`
	PrepareSnapshot string     `json:"next_prepare_snapshot,omitempty"`
	SampledStart    *time.Time `json:"sampled_start,omitempty"`
	SampledEnd      *time.Time `json:"sampled_end,omitempty"`
	ForeignRequests *int64     `json:"foreign_requests"`
	Missing         []string   `json:"missing,omitempty"`
}

func deriveGap(previous *verdict.Record, next verdict.Record, start, end time.Time) GapObservation {
	g := GapObservation{
		Gap:    Gap{BeforeRun: next.ID, Start: start, End: end},
		Source: "derived",
	}
	if previous == nil {
		g.Missing = []string{"opening gap has no preceding run snapshot"}
		return g
	}
	g.PreviousRun = previous.ID
	a, b := previous.EndSnapshot, next.PrepareSnapshot
	if a != nil {
		g.EndSnapshot = previous.ID + "/" + telemetry.ArtifactEndBoundary
		g.SampledStart = &a.CapturedAt
	}
	if b != nil {
		g.PrepareSnapshot = next.ID + "/" + telemetry.ArtifactPrepareBoundary
		g.SampledEnd = &b.StartedAt
	}
	if a == nil || b == nil {
		g.Missing = []string{"missing sealed end or prepare snapshot"}
		return g
	}
	if a.StartedAt.Before(start) || a.CapturedAt.Before(a.StartedAt) || b.CapturedAt.Before(b.StartedAt) ||
		b.CapturedAt.After(end) || !b.StartedAt.After(a.CapturedAt) {
		g.Missing = []string{"end and prepare snapshots do not form an ordered interval between runs"}
		return g
	}
	g.Engine = b.Invocation()
	g.Events.Crashes = a.Crashes(*b)
	g.Events.Restarts = a.Restarts(*b)
	g.Events.OOMs = a.OOMs(*b)
	g.Events.Preemptions = a.Preemptions(*b)
	g.ForeignRequests = a.ForeignRequests(*b)
	idleA, idleB := a.Idle(), b.Idle()
	switch {
	case (g.ForeignRequests != nil && *g.ForeignRequests > 0) || (idleA != nil && !*idleA) || (idleB != nil && !*idleB):
		exclusive := false
		g.Exclusive = &exclusive
	case g.ForeignRequests != nil && idleA != nil && idleB != nil:
		exclusive := true
		g.Exclusive = &exclusive
		// The per-run relays have no requests to drop in an idle, exclusive gap.
		zero := int64(0)
		g.Events.RelayDrops = &zero
	default:
		g.Missing = append(g.Missing, "engine POST counters or queue gauges lack continuity")
	}
	if g.Events.Restarts == nil || g.Events.Crashes == nil {
		g.Missing = append(g.Missing, "serving-unit identity, restart count, health or fatal-log coverage is incomplete")
	}
	if g.Events.OOMs == nil {
		g.Missing = append(g.Missing, "engine OOM log counter lacks continuity")
	}
	if g.Events.Preemptions == nil {
		g.Missing = append(g.Missing, "engine preemption counter lacks continuity")
	}
	return g
}
