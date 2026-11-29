// Package arena runs the private, synthetic loopback arena rehearsal.
package arena

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"automagik.si/lmark/internal/blind"
	"automagik.si/lmark/internal/rating"
	"automagik.si/lmark/internal/scrub"
)

const (
	minimumView = 30 * time.Second
	viewGap     = 10 * time.Second
	idle        = 15 * time.Minute
	drawLimit   = 30
	retention   = 30 * 24 * time.Hour
	notice      = "synthetic-notice/1"
	rules       = "arena-loopback/1"
	view        = "synthetic-recordings/1"
	withheld    = "Measured recordings are awaiting media clearance."
)

type Tier string

const (
	Owner     Tier = "owner"
	Synthetic Tier = "synthetic-validated"
	Public    Tier = "synthetic-public"
)

var tiers = []Tier{Synthetic, Owner, Public}

//go:embed fixtures/one.webm
var one string

//go:embed fixtures/two.webm
var two string

type side struct {
	Run, System  string
	Clip         int
	GatePassed   bool
	Disqualified bool
}

type control struct {
	Pair    [2]string
	Agreed  [3]rating.Outcome
	Readers [3]string
}

func (c control) eligible(person string) bool {
	if c.Agreed[0] != rating.AWin && c.Agreed[0] != rating.BWin {
		return false
	}
	seen := map[string]bool{person: true, "": true}
	for i, reader := range c.Readers {
		if seen[reader] || c.Agreed[i] != c.Agreed[0] {
			return false
		}
		seen[reader] = true
	}
	return true
}

type batch struct {
	Closes time.Time
	Roster rating.Roster
	Sides  map[string]side
	Checks []control
	Text   briefing
	Scan   scrub.Report
	Pin    string
}

type briefing struct {
	Task   string `json:"task"`
	Brief  string `json:"brief"`
	Reason string `json:"reason,omitempty"`
}

func rehearsalBatch(closes time.Time, media bool, scanner string) (batch, error) {
	b := batch{
		Closes: closes.UTC(),
		Roster: rating.Roster{Systems: []string{"Alpha", "Beta"}, SystemAnchor: "Alpha", RunAnchor: "a1"},
		Sides:  make(map[string]side),
		Text:   briefing{Task: "viewer/1", Brief: "Compare the two synthetic dashboard recordings."},
	}
	if !media {
		b.Text.Reason = withheld
	}
	for i, run := range []string{"a1", "a2", "b1", "b2"} {
		system := b.Roster.Systems[i/2]
		loc := []int{99, 199, 79, 79}[i]
		ui := []int{39, 39, 49, 99}[i]
		b.Roster.Builds = append(b.Roster.Builds, rating.Build{Run: run, System: system, LOC: &loc, UI: &ui})
		b.Sides[run] = side{Run: run, System: system, Clip: (i+1)%2 + 1, GatePassed: true}
	}
	for i := 1; i <= 8; i++ {
		a, z := fmt.Sprintf("check-a%d", i), fmt.Sprintf("check-b%d", i)
		b.Sides[a] = side{Run: a, System: "Alpha", Clip: 1, GatePassed: true}
		b.Sides[z] = side{Run: z, System: "Beta", Clip: 2, GatePassed: true}
		b.Checks = append(b.Checks, control{
			Pair: [2]string{a, z}, Agreed: [3]rating.Outcome{rating.AWin, rating.AWin, rating.AWin},
			Readers: [3]string{"reference-1", "reference-2", "reference-3"},
		})
	}
	var err error
	b.Scan, err = blind.VoterText(b.Text, scrub.Dictionary{}, scanner)
	if err != nil {
		return batch{}, err
	}
	return b, nil
}

func (b batch) eligible(a, z string) bool {
	left, right := b.Sides[a], b.Sides[z]
	return left.Run != "" && right.Run != "" && left.System != right.System &&
		left.GatePassed && right.GatePassed && !left.Disqualified && !right.Disqualified
}

func token() string { return rand.Text() }

func sideToken() (string, error) { return blind.VoterHandle(scrub.Dictionary{}) }

func pairKey(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

func validOutcome(o rating.Outcome) bool {
	return o == rating.AWin || o == rating.BWin || o == rating.Tie || o == rating.BothBad
}

var errUnavailable = errors.New("arena unavailable")
