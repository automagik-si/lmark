// Package server serves both the local viewer (`lmark view`) and the cloud leaderboard (`lmark serve`)
// over one unified HTTP API + embedded TypeScript frontend.
package server

import (
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"automagik.si/lmark/internal/preview"
	"automagik.si/lmark/internal/rating"
	"automagik.si/lmark/internal/runstore"
	"automagik.si/lmark/internal/tasks"
)

type Options struct {
	Store       *runstore.Store
	WebFS       fs.FS
	AllowSubmit bool
	SubmitToken string // optional bearer token for POST /api/v1/submissions
	EnableLive  bool   // allow launching local live previews from workspace/
}

type blindPair struct {
	ID        string
	Task      string
	RunA      runstore.RunBundle
	RunB      runstore.RunBundle
	CreatedAt time.Time
	Voted     bool
}

type Server struct {
	opts    Options
	preview *preview.Manager
	mu      sync.Mutex
	pairs   map[string]*blindPair
}

func New(opts Options) *Server {
	return &Server{
		opts:    opts,
		preview: preview.NewManager(),
		pairs:   make(map[string]*blindPair),
	}
}

func (s *Server) Close() {
	s.preview.StopAll()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", s.handleHealth)
	mux.HandleFunc("/api/v1/tasks", s.handleTasks)
	mux.HandleFunc("/api/v1/leaderboard", s.handleLeaderboard)
	mux.HandleFunc("/api/v1/runs", s.handleRuns)
	mux.HandleFunc("/api/v1/runs/", s.handleRunDetail)
	mux.HandleFunc("/api/v1/arena/pair", s.handleArenaPair)
	mux.HandleFunc("/api/v1/arena/video/", s.handleArenaMedia)
	mux.HandleFunc("/api/v1/arena/vote", s.handleArenaVote)
	mux.HandleFunc("/api/v1/submissions", s.handleSubmit)
	mux.HandleFunc("/api/v1/preview/", s.handlePreview)
	mux.HandleFunc("/media/", s.handleMedia)
	mux.Handle("/", s.spaHandler())
	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "lmark"})
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	list, _ := tasks.List()
	runs, _ := s.opts.Store.List("")
	counts := map[string]int{}
	for _, run := range runs {
		counts[run.Meta.Task]++
	}
	type item struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Kind    string `json:"kind"`
		Summary string `json:"summary"`
		Runs    int    `json:"runs"`
	}
	seen := map[string]bool{}
	var out []item
	for _, t := range list {
		seen[t.ID] = true
		out = append(out, item{ID: t.ID, Title: t.Title, Kind: t.Kind, Summary: t.Summary, Runs: counts[t.ID]})
	}
	for id, c := range counts {
		if !seen[id] {
			out = append(out, item{ID: id, Title: id, Kind: "custom", Runs: c})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": out})
}

type LeaderboardRow struct {
	Rank           int     `json:"rank"`
	RankBest       int     `json:"rank_best"`
	RankWorst      int     `json:"rank_worst"`
	SystemKey      string  `json:"system_key"`
	Task           string  `json:"task"`
	User           string  `json:"user"`
	Harness        string  `json:"harness"`
	HarnessVersion string  `json:"harness_version,omitempty"`
	Model          string  `json:"model"`
	Effort         string  `json:"effort,omitempty"`
	Rating         float64 `json:"rating"`
	CIHalfWidth    float64 `json:"ci_half_width"`
	Votes          int     `json:"votes"`
	Wins           int     `json:"wins"`
	Losses         int     `json:"losses"`
	Ties           int     `json:"ties"`
	BothBad        int     `json:"both_bad"`
	RunsCount      int     `json:"runs_count"`
	PassRate       float64 `json:"pass_rate"`
	AvgWallS       float64 `json:"avg_wall_s"`
	AvgFPS         float64 `json:"avg_fps,omitempty"`
	AvgJudgeScore  float64 `json:"avg_judge_score,omitempty"`
	LatestRunID    string  `json:"latest_run_id"`
	HasVideo       bool    `json:"has_video"`
}

func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	taskFilter := strings.TrimSpace(r.URL.Query().Get("task"))
	harnessFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("harness")))
	userFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("user")))
	modelFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("model")))

	runs, err := s.opts.Store.List(taskFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	votes, _ := s.opts.Store.ListVotes(taskFilter)

	// Group runs by SystemKey (User + Harness + Model [+ Effort])
	type sysAgg struct {
		key        string
		task       string
		meta       runstore.RunMeta
		runs       []runstore.RunBundle
		passed     int
		evaled     int
		wallSum    float64
		fpsSum     float64
		fpsN       int
		judgeSum   float64
		judgeN     int
		hasVideo   bool
		latestID   string
	}
	bySys := map[string]*sysAgg{}
	var rosterSystems []string
	var rosterBuilds []rating.Build

	for _, b := range runs {
		if harnessFilter != "" && strings.ToLower(b.Meta.Harness) != harnessFilter {
			continue
		}
		if userFilter != "" && !strings.Contains(strings.ToLower(b.Meta.User), userFilter) {
			continue
		}
		if modelFilter != "" && !strings.Contains(strings.ToLower(b.Meta.Model), modelFilter) {
			continue
		}
		sk := b.Meta.SystemKey()
		agg, ok := bySys[sk]
		if !ok {
			agg = &sysAgg{key: sk, task: b.Meta.Task, meta: b.Meta, latestID: b.Meta.ID}
			bySys[sk] = agg
			rosterSystems = append(rosterSystems, sk)
		}
		agg.runs = append(agg.runs, b)
		agg.wallSum += b.Meta.WallSeconds
		if b.Eval != nil {
			agg.evaled++
			if b.Eval.Passed {
				agg.passed++
			}
			if b.Eval.AvgFPS > 0 {
				agg.fpsSum += b.Eval.AvgFPS
				agg.fpsN++
			}
			if b.Eval.VideoFile != "" {
				agg.hasVideo = true
			}
		}
		if b.Judge != nil {
			agg.judgeSum += b.Judge.Overall
			agg.judgeN++
		}
		loc := b.Meta.SourceLOC
		rosterBuilds = append(rosterBuilds, rating.Build{Run: b.Meta.ID, System: sk, LOC: &loc})
	}

	// Compute Bradley-Terry ratings using internal/rating (and online Elo fallback while graph is sparse/separated).
	btScores := map[string]rating.Row{}
	btCounts := map[string]rating.Tally{}
	eloFallback := map[string]float64{}
	if len(rosterSystems) >= 2 && len(votes) > 0 {
		roster := rating.Roster{Systems: rosterSystems, Builds: rosterBuilds}
		var ballots []rating.Ballot
		buildSys := map[string]string{}
		for _, b := range rosterBuilds {
			buildSys[b.Run] = b.System
		}
		for _, sk := range rosterSystems {
			eloFallback[sk] = 1000.0
		}
		for _, v := range votes {
			sa, oka := buildSys[v.RunA]
			sb, okb := buildSys[v.RunB]
			if !oka || !okb || sa == sb {
				continue
			}
			voterKey := v.Voter
			if voterKey == "" {
				voterKey = "anon"
			}
			ballots = append(ballots, rating.Ballot{
				A:       v.RunA,
				B:       v.RunB,
				Voter:   voterKey + "#" + v.ID,
				Outcome: rating.Outcome(v.Outcome),
			})
			// Smooth online Elo update used only when BT MLE is pending (sparse/separated early votes).
			if v.Outcome != "both_bad" {
				ra, rb := eloFallback[sa], eloFallback[sb]
				ea := 1.0 / (1.0 + math.Pow(10, (rb-ra)/400.0))
				saScore := 0.5
				if v.Outcome == "A" {
					saScore = 1.0
				} else if v.Outcome == "B" {
					saScore = 0.0
				}
				const k = 32.0
				eloFallback[sa] = ra + k*(saScore-ea)
				eloFallback[sb] = rb + k*((1.0-saScore)-(1.0-ea))
			}
		}
		if len(ballots) > 0 {
			if rec, err := rating.Aggregate(roster, ballots); err == nil {
				if res, err := rating.Evaluate(roster, rec, rating.CutPolicy{Tier: rating.Validated}); err == nil {
					for _, row := range res.Systems.Rows {
						btScores[row.ID] = row
					}
					btCounts = res.Systems.Counts
				}
			}
		}
	}

	rows := make([]LeaderboardRow, 0, len(bySys))
	for _, agg := range bySys {
		r := LeaderboardRow{
			SystemKey:      agg.key,
			Task:           agg.task,
			User:           agg.meta.User,
			Harness:        agg.meta.Harness,
			HarnessVersion: agg.meta.HarnessVersion,
			Model:          agg.meta.Model,
			Effort:         agg.meta.Effort,
			Rating:         1000,
			RunsCount:      len(agg.runs),
			AvgWallS:       math.Round((agg.wallSum/float64(len(agg.runs)))*10) / 10,
			LatestRunID:    agg.latestID,
			HasVideo:       agg.hasVideo,
		}
		if agg.evaled > 0 {
			r.PassRate = math.Round((float64(agg.passed)/float64(agg.evaled))*1000) / 10
		}
		if agg.fpsN > 0 {
			r.AvgFPS = math.Round((agg.fpsSum/float64(agg.fpsN))*10) / 10
		}
		if agg.judgeN > 0 {
			r.AvgJudgeScore = math.Round((agg.judgeSum/float64(agg.judgeN))*10) / 10
		}
		if t, ok := btCounts[agg.key]; ok {
			r.Wins = t.Wins
			r.Losses = t.Losses
			r.Ties = t.Ties
			r.BothBad = t.BothBad
			r.Votes = t.Total()
		}
		if br, ok := btScores[agg.key]; ok {
			// internal/rating already outputs 1000-anchored Elo scale.
			r.Rating = math.Round(br.Value*10) / 10
			r.CIHalfWidth = math.Round(((br.Upper-br.Lower)/2.0)*10) / 10
			r.RankBest = br.Rank.Best
			r.RankWorst = br.Rank.Worst
		} else if er, ok := eloFallback[agg.key]; ok && r.Votes > 0 {
			r.Rating = math.Round(er*10) / 10
		}
		rows = append(rows, r)
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Rating != rows[j].Rating {
			return rows[i].Rating > rows[j].Rating
		}
		if rows[i].AvgJudgeScore != rows[j].AvgJudgeScore {
			return rows[i].AvgJudgeScore > rows[j].AvgJudgeScore
		}
		if rows[i].PassRate != rows[j].PassRate {
			return rows[i].PassRate > rows[j].PassRate
		}
		return rows[i].AvgWallS < rows[j].AvgWallS
	})
	for i := range rows {
		rows[i].Rank = i + 1
		if rows[i].RankBest == 0 {
			rows[i].RankBest = i + 1
			rows[i].RankWorst = i + 1
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"task":        taskFilter,
		"total_runs":  len(runs),
		"total_votes": len(votes),
		"rows":        rows,
	})
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	taskFilter := strings.TrimSpace(r.URL.Query().Get("task"))
	runs, err := s.opts.Store.List(taskFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleRunDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/runs/")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "missing run id")
		return
	}
	b, err := s.opts.Store.Load(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// handleArenaPair returns a strictly blind video pair with opaque media URLs
// (never leaking user, model, harness, or run ID before voting).
func (s *Server) handleArenaPair(w http.ResponseWriter, r *http.Request) {
	taskFilter := strings.TrimSpace(r.URL.Query().Get("task"))
	runs, err := s.opts.Store.List(taskFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Prefer runs with showcase.mp4 recorded
	var videoRuns []runstore.RunBundle
	for _, b := range runs {
		if b.Eval != nil && b.Eval.VideoFile != "" {
			if _, err := os.Stat(filepath.Join(b.Dir, b.Eval.VideoFile)); err == nil {
				videoRuns = append(videoRuns, b)
			}
		}
	}
	if len(videoRuns) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"reason":    "Need at least 2 evaluated runs with showcase.mp4 videos in this task to start a blind video battle.",
		})
		return
	}

	// Group by task so both videos always compare the exact same benchmark task
	byTask := map[string][]runstore.RunBundle{}
	for _, b := range videoRuns {
		byTask[b.Meta.Task] = append(byTask[b.Meta.Task], b)
	}
	var eligibleTasks []string
	for tid, list := range byTask {
		if len(list) >= 2 {
			eligibleTasks = append(eligibleTasks, tid)
		}
	}
	if len(eligibleTasks) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"reason":    "Need at least 2 runs with videos on the same task.",
		})
		return
	}
	chosenTask := eligibleTasks[mrand.IntN(len(eligibleTasks))]
	pool := byTask[chosenTask]

	// Pick two distinct runs (prefer distinct SystemKeys)
	var a, b runstore.RunBundle
	foundDiffSys := false
	for tries := 0; tries < 25; tries++ {
		i := mrand.IntN(len(pool))
		j := mrand.IntN(len(pool))
		if i == j {
			continue
		}
		if pool[i].Meta.SystemKey() != pool[j].Meta.SystemKey() {
			a, b = pool[i], pool[j]
			foundDiffSys = true
			break
		}
	}
	if !foundDiffSys {
		a, b = pool[0], pool[1]
	}

	pairID := randomHex(12)
	s.mu.Lock()
	// Prune stale pairs older than 2 hours
	cutoff := time.Now().Add(-2 * time.Hour)
	for k, p := range s.pairs {
		if p.CreatedAt.Before(cutoff) {
			delete(s.pairs, k)
		}
	}
	s.pairs[pairID] = &blindPair{
		ID:        pairID,
		Task:      chosenTask,
		RunA:      a,
		RunB:      b,
		CreatedAt: time.Now(),
	}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"pair_id":   pairID,
		"task":      chosenTask,
		"side_a": map[string]string{
			"video_url": "/api/v1/arena/video/" + pairID + "/a",
		},
		"side_b": map[string]string{
			"video_url": "/api/v1/arena/video/" + pairID + "/b",
		},
	})
}

func (s *Server) handleArenaMedia(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/arena/video/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeErr(w, http.StatusBadRequest, "invalid arena video path")
		return
	}
	pairID, side := parts[0], parts[1]
	s.mu.Lock()
	p, ok := s.pairs[pairID]
	s.mu.Unlock()
	if !ok {
		writeErr(w, http.StatusNotFound, "pair not found")
		return
	}
	var target runstore.RunBundle
	switch side {
	case "a":
		target = p.RunA
	case "b":
		target = p.RunB
	default:
		writeErr(w, http.StatusBadRequest, "side must be a or b")
		return
	}
	if target.Eval == nil || target.Eval.VideoFile == "" {
		writeErr(w, http.StatusNotFound, "video unavailable")
		return
	}
	fp := filepath.Join(target.Dir, target.Eval.VideoFile)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fp)
}

func (s *Server) handleArenaVote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		PairID  string `json:"pair_id"`
		Outcome string `json:"outcome"` // "A" | "B" | "tie" | "both_bad"
		Voter   string `json:"voter"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	switch req.Outcome {
	case "A", "B", "tie", "both_bad":
	default:
		writeErr(w, http.StatusBadRequest, "outcome must be A, B, tie, or both_bad")
		return
	}

	s.mu.Lock()
	p, ok := s.pairs[req.PairID]
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "pair expired or not found")
		return
	}
	if p.Voted {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "pair already voted")
		return
	}
	p.Voted = true
	s.mu.Unlock()

	voter := strings.TrimSpace(req.Voter)
	if voter == "" {
		voter = "local-voter"
	}
	vote := runstore.VoteRecord{
		ID:        randomHex(8),
		Task:      p.Task,
		RunA:      p.RunA.Meta.ID,
		RunB:      p.RunB.Meta.ID,
		Outcome:   req.Outcome,
		Voter:     voter,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.opts.Store.AppendVote(vote); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Reveal both identities ONLY AFTER the vote is recorded!
	writeJSON(w, http.StatusOK, map[string]any{
		"recorded": true,
		"vote_id":  vote.ID,
		"outcome":  vote.Outcome,
		"reveal_a": p.RunA,
		"reveal_b": p.RunB,
	})
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if !s.opts.AllowSubmit {
		writeErr(w, http.StatusForbidden, "submissions disabled on this server")
		return
	}
	if s.opts.SubmitToken != "" {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if auth != s.opts.SubmitToken {
			writeErr(w, http.StatusUnauthorized, "invalid submission token")
			return
		}
	}
	// Accept up to 256 MiB multipart form (meta + eval + judge + showcase.mp4 + screenshots)
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	metaRaw := r.FormValue("meta")
	if metaRaw == "" {
		writeErr(w, http.StatusBadRequest, "missing meta JSON")
		return
	}
	var meta runstore.RunMeta
	if err := json.Unmarshal([]byte(metaRaw), &meta); err != nil || meta.Task == "" || meta.User == "" || meta.Harness == "" || meta.Model == "" {
		writeErr(w, http.StatusBadRequest, "meta must include task, user, harness, and model")
		return
	}

	runID, dir, err := s.opts.Store.NewRunDir(meta.Task, meta.Harness, meta.Model)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	meta.ID = runID
	if err := s.opts.Store.SaveMeta(dir, meta); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if evalRaw := r.FormValue("eval"); evalRaw != "" {
		var ev runstore.EvalReport
		if json.Unmarshal([]byte(evalRaw), &ev) == nil {
			ev.RunID = runID
			_ = s.opts.Store.SaveEval(dir, ev)
		}
	}
	if judgeRaw := r.FormValue("judge"); judgeRaw != "" {
		var jr runstore.JudgeReport
		if json.Unmarshal([]byte(judgeRaw), &jr) == nil {
			jr.RunID = runID
			_ = s.opts.Store.SaveJudge(dir, jr)
		}
	}
	if f, _, err := r.FormFile("video"); err == nil {
		defer f.Close()
		dst, derr := os.Create(filepath.Join(dir, "showcase.mp4"))
		if derr == nil {
			_, _ = io.Copy(dst, f)
			_ = dst.Close()
		}
	}
	for _, fh := range r.MultipartForm.File["screenshots"] {
		name := filepath.Base(fh.Filename)
		if f, err := fh.Open(); err == nil {
			dst, derr := os.Create(filepath.Join(dir, "screenshots", name))
			if derr == nil {
				_, _ = io.Copy(dst, f)
				_ = dst.Close()
			}
			_ = f.Close()
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":     true,
		"run_id": runID,
		"url":    "/runs/" + runID,
	})
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if !s.opts.EnableLive {
		writeErr(w, http.StatusForbidden, "live previews are only available in local lmark view mode")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/preview/")
	b, err := s.opts.Store.Load(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	inst, err := s.preview.Start(b.Meta.ID, filepath.Join(b.Dir, "workspace"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": inst.URL, "port": inst.Port})
}

func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	// URL format: /media/<task>/<slug>/<relative-file>
	rel := strings.TrimPrefix(r.URL.Path, "/media/")
	if rel == "" || strings.Contains(rel, "..") {
		writeErr(w, http.StatusBadRequest, "invalid media path")
		return
	}
	fp := filepath.Join(s.opts.Store.RunsDir(), filepath.FromSlash(rel))
	if st, err := os.Stat(fp); err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "media not found")
		return
	}
	http.ServeFile(w, r, fp)
}

func (s *Server) spaHandler() http.Handler {
	if s.opts.WebFS == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web frontend not embedded", http.StatusNotFound)
		})
	}
	fileSrv := http.FileServer(http.FS(s.opts.WebFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := s.opts.WebFS.Open(p); err == nil {
			_ = f.Close()
			fileSrv.ServeHTTP(w, r)
			return
		}
		// SPA fallback to index.html
		raw, err := fs.ReadFile(s.opts.WebFS, "index.html")
		if err != nil {
			http.Error(w, "index.html missing", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(raw)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}
