package arena

import (
	"fmt"
	"sort"
	"time"

	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/rating"
)

type rejection struct {
	status  int
	message string
	retry   time.Duration
}

func (r *rejection) Error() string { return r.message }

func failure(status int, message string) error {
	return &rejection{status: status, message: message}
}

func (e *engine) reject(now time.Time, s *session, metric string, err error) error {
	if save := e.commit(event{At: now, Kind: "metric", Person: s.Person, ID: s.ID, Status: metric}); save != nil {
		return save
	}
	return err
}

func (e *engine) charge(now time.Time, s *session) error {
	keys := [3]string{s.Person, s.Credential, s.Device}
	for i, id := range keys {
		keys[i] = probe.Digest([]byte(id))
	}
	var retry time.Duration
	for i, id := range keys {
		count := 0
		var oldest time.Time
		for _, d := range e.debits {
			if d.Limits[i] == id {
				if count == 0 {
					oldest = d.At
				}
				count++
			}
		}
		if count >= drawLimit {
			retry = max(retry, oldest.Add(time.Hour).Sub(now))
		}
	}
	if retry > 0 {
		return e.reject(now, s, "limited", &rejection{status: 429, message: "assignment limit reached", retry: retry})
	}
	e.debits = append(e.debits, debit{At: now, Limits: keys})
	return e.ledger.write("limits.json", e.debits, false)
}

type drawHistory struct {
	seen, controls  map[[2]string]bool
	revealed        map[string]bool
	systems, runs   map[[2]string]int
	position, slot  int
	checked, missed bool
}

func (e *engine) history(s *session) drawHistory {
	h := drawHistory{
		seen: make(map[[2]string]bool), controls: make(map[[2]string]bool), revealed: make(map[string]bool),
		systems: make(map[[2]string]int), runs: make(map[[2]string]int),
	}
	for _, d := range e.draws {
		key := pairKey(d.Runs[0], d.Runs[1])
		if d.Session == s.ID && d.Position > h.position {
			h.position, h.slot = d.Position, d.CheckSlot
		}
		if d.Check == "" {
			h.systems[pairKey(e.batch.Sides[key[0]].System, e.batch.Sides[key[1]].System)]++
			h.runs[key]++
		} else if d.Session == s.ID {
			h.checked = h.checked || d.Vote != nil
			h.missed = h.missed || (d.Vote == nil && d.Ended != "")
		}
		if d.Person == s.Person {
			if d.Check != "" {
				h.controls[key] = true
			} else {
				h.seen[key] = true
			}
			if d.Vote != nil {
				h.revealed[key[0]], h.revealed[key[1]] = true, true
			}
		}
	}
	return h
}

func (e *engine) ordinary(h drawHistory) ([2]string, bool) {
	pools := make(map[[2]string][][2]string)
	for i, a := range e.batch.Roster.Builds {
		for _, z := range e.batch.Roster.Builds[i+1:] {
			key := pairKey(a.Run, z.Run)
			if !e.batch.eligible(a.Run, z.Run) || h.seen[key] || h.revealed[a.Run] || h.revealed[z.Run] {
				continue
			}
			systems := pairKey(a.System, z.System)
			pools[systems] = append(pools[systems], key)
		}
	}
	systemKeys := make([][2]string, 0, len(pools))
	for key := range pools {
		systemKeys = append(systemKeys, key)
	}
	systems, ok := e.leastAssigned(systemKeys, h.systems)
	if !ok {
		return [2]string{}, false
	}
	return e.leastAssigned(pools[systems], h.runs)
}

func (e *engine) leastAssigned(keys [][2]string, counts map[[2]string]int) ([2]string, bool) {
	var selected [2]string
	n := 0
	for _, key := range keys {
		if n == 0 || counts[key] < counts[selected] {
			selected, n = key, 1
		} else if counts[key] == counts[selected] {
			n++
			if e.random(n) == 0 {
				selected = key
			}
		}
	}
	return selected, n > 0
}

type pairResponse struct {
	briefing
	Handle  string     `json:"handle,omitempty"`
	A       string     `json:"a,omitempty"`
	B       string     `json:"b,omitempty"`
	Minimum int        `json:"minimum,omitempty"`
	Expires *time.Time `json:"expires,omitempty"`
}

func (e *engine) draw(now time.Time, s *session) (*assignment, string, error) {
	if s.Status != "" {
		return nil, "Session complete.", nil
	}
	if e.batch.Text.Reason != "" {
		return nil, e.batch.Text.Reason, nil
	}
	if d := e.outstanding(s.Person); d != nil {
		if d.Session != s.ID {
			return nil, "", failure(409, "assignment is already reserved")
		}
		return d, "", nil
	}
	h := e.history(s)
	position := h.position + 1
	slot := h.slot
	if (position-1)%4 == 0 {
		slot = e.random(4) + 1
	}
	pair, ordinary := e.ordinary(h)
	var answer rating.Outcome
	if (position-1)%4+1 == slot || (!ordinary && !h.checked && !h.missed) {
		var options []control
		for _, c := range e.batch.Checks {
			if c.eligible(s.Person) && !h.controls[pairKey(c.Pair[0], c.Pair[1])] &&
				!h.revealed[c.Pair[0]] && !h.revealed[c.Pair[1]] &&
				e.batch.eligible(c.Pair[0], c.Pair[1]) {
				options = append(options, c)
			}
		}
		if len(options) == 0 {
			if err := e.revoke(now, s, "held"); err != nil {
				return nil, "", err
			}
			return nil, "No eligible comparison is available.", nil
		}
		chosen := options[e.random(len(options))]
		pair, answer = chosen.Pair, chosen.Agreed[0]
	} else if !ordinary {
		return nil, "No eligible comparison is available.", nil
	}

	if err := e.charge(now, s); err != nil {
		return nil, "", err
	}
	d := &assignment{
		Handle: token(), Session: s.ID, Person: s.Person, Runs: pair,
		Expires: minTime(now.Add(idle), e.batch.Closes), Check: answer, Position: position, CheckSlot: slot,
	}
	if e.random(2) == 1 {
		d.Runs[0], d.Runs[1] = d.Runs[1], d.Runs[0]
		switch answer {
		case rating.AWin:
			d.Check = rating.BWin
		case rating.BWin:
			d.Check = rating.AWin
		}
	}
	for i := range d.Sides {
		handle, err := sideToken()
		if err != nil {
			return nil, "", err
		}
		d.Sides[i] = handle
	}
	if err := e.commit(event{At: now, Kind: "draw", Person: s.Person, Draw: d}); err != nil {
		return nil, "", err
	}
	return d, "", nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

type viewRequest struct {
	Handle       string `json:"handle"`
	Side         string `json:"side"`
	Action       string `json:"action"`
	Continuation string `json:"continuation"`
	Playing      bool   `json:"playing"`
	Visible      bool   `json:"visible"`
	Focused      bool   `json:"focused"`
}

type observation struct {
	side         int
	last         time.Time
	continuation string
	active       bool
}

type viewResponse struct {
	Continuation string `json:"continuation"`
	Seconds      [2]int `json:"seconds"`
}

func (e *engine) observe(now time.Time, s *session, r viewRequest) (viewResponse, error) {
	d := e.draws[r.Handle]
	if d == nil || d.Session != s.ID || d.Ended != "" || s.Status != "" {
		return viewResponse{}, failure(409, "assignment is unavailable")
	}
	if r.Side != "A" && r.Side != "B" || r.Action != "start" && r.Action != "update" && r.Action != "pause" {
		return viewResponse{}, failure(400, "invalid viewing observation")
	}
	side := 0
	if r.Side == "B" {
		side = 1
	}
	o := e.timing[d.Handle]
	if o == nil {
		o = &observation{}
		e.timing[d.Handle] = o
	}
	gap := now.Sub(o.last)
	if r.Action == "start" {
		if r.Continuation != "" || (o.continuation != "" && gap <= viewGap) {
			return viewResponse{}, failure(409, "viewing stream is already active")
		}
	} else if r.Continuation == "" || r.Continuation != o.continuation {
		return viewResponse{}, failure(409, "stale viewing continuation")
	}
	active := r.Action != "pause" && r.Playing && r.Visible && r.Focused
	credit := d.Credit
	if r.Action == "update" && o.active && active && o.side == side && gap > 0 && gap <= viewGap {
		credit[side] = min(minimumView, credit[side]+gap)
	}
	if err := e.commit(event{At: now, Kind: "view", ID: d.Handle, Person: s.Person, Credit: credit}); err != nil {
		return viewResponse{}, err
	}
	o.last, o.active, o.side, o.continuation = now, active, side, token()
	return viewResponse{o.continuation, [2]int{int(credit[0] / time.Second), int(credit[1] / time.Second)}}, nil
}

type voteResponse struct {
	Receipt string    `json:"receipt"`
	Reveal  [2]string `json:"reveal"`
}

func (e *engine) vote(now time.Time, s *session, handle string, outcome rating.Outcome) (voteResponse, error) {
	d := e.draws[handle]
	if d == nil || d.Session != s.ID || !validOutcome(outcome) {
		return voteResponse{}, failure(409, "invalid or unavailable ballot")
	}
	if d.Vote != nil {
		if err := e.reject(now, s, "repeat", nil); err != nil {
			return voteResponse{}, err
		}
		if d.Vote.Outcome != outcome {
			return voteResponse{}, failure(409, "ballot is already locked")
		}
		return e.reveal(d, d.Vote), nil
	}
	if d.Ended != "" || s.Status != "" || s.Consent != notice {
		return voteResponse{}, failure(409, "assignment is unavailable")
	}
	if d.Credit[0] < minimumView || d.Credit[1] < minimumView {
		return voteResponse{}, e.reject(now, s, "time", failure(409, "each side requires 30 credited seconds"))
	}
	status := ""
	if d.Check == "" {
		for _, old := range e.draws {
			if old.Person == s.Person && old.Check == "" && old.Vote != nil &&
				pairKey(old.Runs[0], old.Runs[1]) == pairKey(d.Runs[0], d.Runs[1]) {
				return voteResponse{}, e.reject(now, s, "repeat", failure(409, "ballot is already locked"))
			}
		}
	} else if d.Check != outcome {
		status = "purged"
	}
	vote := &ballot{Outcome: outcome, Receipt: token()}
	if err := e.commit(event{At: now, Kind: "vote", Person: s.Person, ID: handle, Status: status, Vote: vote}); err != nil {
		return voteResponse{}, err
	}
	return e.reveal(d, vote), nil
}

func (e *engine) reveal(d *assignment, vote *ballot) voteResponse {
	return voteResponse{vote.Receipt, [2]string{e.batch.Sides[d.Runs[0]].System, e.batch.Sides[d.Runs[1]].System}}
}

func (e *engine) skip(now time.Time, s *session, handle string) error {
	d := e.draws[handle]
	if d == nil || d.Session != s.ID || d.Ended != "" {
		return failure(409, "assignment is unavailable")
	}
	return e.commit(event{At: now, Kind: "skip", Person: s.Person, ID: handle})
}

func (e *engine) revoke(now time.Time, s *session, status string) error {
	if d := e.outstanding(s.Person); d != nil && d.Session == s.ID {
		if err := e.skip(now, s, d.Handle); err != nil {
			return err
		}
	}
	if err := e.commit(event{At: now, Kind: "revoke", Person: s.Person, ID: s.ID, Status: status, Session: &session{Receipt: token()}}); err != nil {
		return err
	}
	return e.correct(now, s.Tier, fmt.Sprintf("session %s", status))
}

func (e *engine) sortedSessions() []*session {
	out := make([]*session, 0, len(e.sessions))
	for _, s := range e.sessions {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
