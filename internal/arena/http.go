package arena

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/rating"
)

const sessionCookie = "__Host-lmark-arena"
const deviceCookie = "__Host-lmark-device"

type shell struct {
	e       *engine
	origin  string
	outputs [2]string
}

func privateHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Permissions-Policy", "publickey-credentials-get=(), publickey-credentials-create=(), camera=(), microphone=(), geolocation=()")
}

func cookie(w http.ResponseWriter, name, value string, maxAge int, expiry time.Time) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: maxAge, Expires: expiry})
}

func readCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || len(c.Value) != len(tokenExample) {
		return ""
	}
	return c.Value
}

const tokenExample = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func forgetCookies(w http.ResponseWriter) {
	cookie(w, sessionCookie, "", -1, time.Unix(1, 0).UTC())
	cookie(w, deviceCookie, "", -1, time.Unix(1, 0).UTC())
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	code, message := http.StatusServiceUnavailable, "arena unavailable"
	var r *rejection
	if errors.As(err, &r) {
		code, message = r.status, r.message
		if r.retry > 0 {
			w.Header().Set("Retry-After", secondsHeader(r.retry))
		}
	}
	writeJSON(w, code, map[string]string{"error": message})
}

func secondsHeader(d time.Duration) string {
	return strconv.Itoa(int(math.Ceil(d.Seconds())))
}

func decode(w http.ResponseWriter, r *http.Request, value any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil || d.Decode(new(any)) != io.EOF {
		return failure(400, "invalid request body")
	}
	return nil
}

func (h shell) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	privateHeaders(w)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", shellPolicy(h.outputs))
	if "https://"+r.Host != h.origin {
		writeError(w, failure(421, "arena host is unavailable"))
		return
	}
	if r.URL.RawQuery != "" || r.URL.RawPath != "" {
		writeError(w, failure(404, "route is unavailable"))
		return
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/methodology" || r.URL.Path == "/privacy" ||
		strings.HasPrefix(r.URL.Path, "/board/arena/")) {
		h.page(w, r.URL.Path)
		return
	}
	get := r.Method == http.MethodGet && (r.URL.Path == "/session" || r.URL.Path == "/boards" ||
		strings.HasPrefix(r.URL.Path, "/boards/arena/"))
	post := r.Method == http.MethodPost
	if !get && !post {
		writeError(w, failure(405, "method is unavailable"))
		return
	}
	site, origin := r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin")
	if site != "" && site != "same-origin" || origin != "" && origin != h.origin ||
		post && (origin == "" || r.Header.Get("Content-Type") != "application/json") ||
		get && r.Header.Get("X-Arena-Client") != "shell" {
		writeError(w, failure(403, "arena requires a same-origin request"))
		return
	}
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	defer h.e.notify()
	now := h.e.now()
	if err := h.e.advance(now); err != nil {
		writeError(w, err)
		return
	}
	if !now.Before(h.e.batch.Closes) {
		forgetCookies(w)
		writeError(w, failure(403, "batch is closed"))
		return
	}
	if post && r.URL.Path == "/sessions" {
		h.login(w, r, now)
		return
	}
	s := h.e.sessions[readCookie(r, sessionCookie)]
	if s == nil || h.e.current[s.Person] != s.ID || s.Consent != notice || s.Status == "revoked" {
		writeError(w, failure(401, "local session required"))
		return
	}
	if post && r.Header.Get("X-Arena-CSRF") != s.CSRF {
		writeError(w, failure(403, "arena request was not authorized"))
		return
	}
	if get {
		if r.URL.Path == "/session" {
			writeJSON(w, 200, map[string]string{"csrf": s.CSRF, "tier": string(s.Tier)})
		} else {
			h.boards(w, s, strings.TrimPrefix(r.URL.Path, "/boards"))
		}
		return
	}
	result, err := h.action(w, r, now, s)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (h shell) login(w http.ResponseWriter, r *http.Request, now time.Time) {
	var req struct{ Code, Consent string }
	if err := decode(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	s, err := h.e.login(now, req.Code, req.Consent, readCookie(r, deviceCookie))
	if err != nil {
		writeError(w, err)
		return
	}
	cookie(w, sessionCookie, s.ID, 0, h.e.batch.Closes)
	cookie(w, deviceCookie, s.Device, 0, h.e.batch.Closes)
	writeJSON(w, 200, map[string]string{"csrf": s.CSRF, "tier": string(s.Tier)})
}

func (h shell) action(w http.ResponseWriter, r *http.Request, now time.Time, s *session) (any, error) {
	switch r.URL.Path {
	case "/pairs":
		if err := decode(w, r, &struct{}{}); err != nil {
			return nil, err
		}
		d, reason, err := h.e.draw(now, s)
		out := pairResponse{briefing: h.e.batch.Text}
		out.Reason = reason
		if d != nil {
			out.Handle, out.Expires, out.Minimum = d.Handle, &d.Expires, int(minimumView/time.Second)
			out.A = h.outputs[0] + assetPath(d.Sides[0], "index.html")
			out.B = h.outputs[1] + assetPath(d.Sides[1], "index.html")
		}
		return out, err
	case "/view":
		var req viewRequest
		if err := decode(w, r, &req); err != nil {
			return nil, err
		}
		return h.e.observe(now, s, req)
	case "/votes":
		var req struct {
			Handle  string
			Outcome rating.Outcome
		}
		if err := decode(w, r, &req); err != nil {
			return nil, err
		}
		return h.e.vote(now, s, req.Handle, req.Outcome)
	case "/pairs/skip":
		var req struct{ Handle string }
		if err := decode(w, r, &req); err != nil {
			return nil, err
		}
		return struct{}{}, h.e.skip(now, s, req.Handle)
	case "/sessions/close":
		if err := decode(w, r, &struct{}{}); err != nil {
			return nil, err
		}
		err := h.e.finish(now, s)
		return map[string]string{"receipt": s.Receipt}, err
	case "/consent/withdraw":
		if err := decode(w, r, &struct{}{}); err != nil {
			return nil, err
		}
		if err := h.e.withdraw(now, s.Person); err != nil {
			return nil, err
		}
		forgetCookies(w)
		return struct{}{}, nil
	default:
		return nil, failure(404, "route is unavailable")
	}
}

func (h shell) boards(w http.ResponseWriter, s *session, path string) {
	if s.Tier != Owner {
		writeError(w, failure(403, "the rehearsal boards are owner-only"))
		return
	}
	type board struct {
		ID, Previous, Reason string
		Supersedes           []string
		SupersededBy         string
		Tier                 Tier
		Systems              rating.Board
		Sufficiency          rating.Sufficiency
	}
	out := make([]board, 0, len(h.e.cuts))
	superseded := make(map[string]string)
	for _, c := range h.e.cuts {
		for _, id := range c.Supersedes {
			superseded[id] = c.ID
		}
	}
	for _, c := range h.e.cuts {
		b := board{c.ID, c.Previous, c.Reason, c.Supersedes, superseded[c.ID], c.Tier, c.Result.Systems, c.Result.Sufficiency}
		if path == "/"+c.ID {
			writeJSON(w, 200, b)
			return
		}
		out = append(out, b)
	}
	if path != "" {
		writeError(w, failure(404, "private cut is unavailable"))
		return
	}
	writeJSON(w, 200, out)
}

func assetPath(handle, file string) string { return "/s/" + handle + "/" + file }

type output struct {
	e              *engine
	origin, parent string
	index          int
	page           document
	clips          [2]asset
}

func newOutput(e *engine, origin, parent string, index int) output {
	return output{e: e, origin: origin, parent: parent, index: index, page: player(parent),
		clips: [2]asset{newAsset("video/webm", one), newAsset("video/webm", two)}}
}

func (h output) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	privateHeaders(w)
	w.Header().Set("Content-Security-Policy", h.page.policy(h.origin, h.parent))
	if r.Method != "GET" && r.Method != "HEAD" || "https://"+r.Host != h.origin ||
		r.URL.RawQuery != "" || r.URL.RawPath != "" {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) != 4 || parts[1] != "s" || (parts[3] != "index.html" && parts[3] != "recording.webm") {
		http.NotFound(w, r)
		return
	}
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	now := h.e.now()
	if h.e.ledger.dead != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	for _, d := range h.e.draws {
		if d.Sides[h.index] != parts[2] || d.Ended != "" || !now.Before(d.Expires) {
			continue
		}
		served := h.page.asset
		if parts[3] == "recording.webm" {
			clip := h.e.batch.Sides[d.Runs[h.index]].Clip
			if clip < 1 || clip > len(h.clips) {
				break
			}
			served = h.clips[clip-1]
		}
		served.serve(w, r)
		return
	}
	http.NotFound(w, r)
}
