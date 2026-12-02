package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"automagik.si/lmark/internal/client"
	"automagik.si/lmark/internal/runstore"
	"automagik.si/lmark/internal/server"
	"automagik.si/lmark/web"
)

func seedRun(t *testing.T, st *runstore.Store, task, user, h, model string, fps, judgeScore float64) runstore.RunBundle {
	t.Helper()
	id, dir, err := st.NewRunDir(task, h, model)
	if err != nil {
		t.Fatal(err)
	}
	meta := runstore.RunMeta{
		ID:          id,
		Task:        task,
		User:        user,
		Harness:     h,
		Model:       model,
		StartedAt:   time.Now().UTC(),
		EndedAt:     time.Now().UTC().Add(45 * time.Second),
		WallSeconds: 45,
		SourceLOC:   1200,
	}
	if err := st.SaveMeta(dir, meta); err != nil {
		t.Fatal(err)
	}
	ev := runstore.EvalReport{
		RunID:         id,
		Task:          task,
		EvaluatedAt:   time.Now().UTC(),
		Passed:        true,
		HTTPStatus:    200,
		NonBlankRatio: 0.65,
		TestsPassed:   12,
		AvgFPS:        fps,
		VideoFile:     "showcase.mp4",
	}
	if err := st.SaveEval(dir, ev); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "showcase.mp4"), []byte("fake-mp4-bytes-for-test"), 0o644); err != nil {
		t.Fatal(err)
	}
	jr := runstore.JudgeReport{
		RunID:        id,
		JudgeHarness: "claude",
		JudgeModel:   "opus",
		JudgedAt:     time.Now().UTC(),
		Overall:      judgeScore,
		Summary:      "Solid build",
		Criteria:     []runstore.CriterionScore{{ID: "visual_fidelity", Score: 8.5, Notes: "Good"}},
	}
	if err := st.SaveJudge(dir, jr); err != nil {
		t.Fatal(err)
	}
	return runstore.RunBundle{Meta: meta, Eval: &ev, Judge: &jr, Dir: dir}
}

func TestBlindArenaNoLeakAndBradleyTerryRanking(t *testing.T) {
	st, err := runstore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seedRun(t, st, "dusk-regatta", "bob", "agy", "neon", 60.0, 88.0)
	seedRun(t, st, "dusk-regatta", "alice", "dsh", "inkling-2-mini-prime", 58.0, 84.0)

	wfs, err := web.DistFS()
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(server.Options{Store: st, WebFS: wfs, AllowSubmit: true})
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Request blind pair and assert ZERO identity leakage!
	resp, err := http.Get(ts.URL + "/api/v1/arena/pair?task=dusk-regatta")
	if err != nil {
		t.Fatal(err)
	}
	var rawBuf bytes.Buffer
	_, _ = rawBuf.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	rawStr := strings.ToLower(rawBuf.String())
	for _, forbidden := range []string{"bob", "alice", "agy", "dsh", "neon", "inkling"} {
		if strings.Contains(rawStr, forbidden) {
			t.Fatalf("blind arena pair leaked %q in payload: %s", forbidden, rawBuf.String())
		}
	}
	var pair struct {
		Available bool   `json:"available"`
		PairID    string `json:"pair_id"`
		SideA     struct {
			VideoURL string `json:"video_url"`
		} `json:"side_a"`
	}
	if err := json.Unmarshal(rawBuf.Bytes(), &pair); err != nil || !pair.Available {
		t.Fatalf("expected available pair, got %s", rawBuf.String())
	}

	// 2. Opaque video URL streams cleanly
	vResp, err := http.Get(ts.URL + pair.SideA.VideoURL)
	if err != nil || vResp.StatusCode != 200 {
		t.Fatalf("arena video GET failed: err=%v status=%v", err, vResp)
	}
	_ = vResp.Body.Close()

	// 3. Submit blind vote -> identities revealed post-vote
	voteBody, _ := json.Marshal(map[string]string{"pair_id": pair.PairID, "outcome": "A", "voter": "tester"})
	vr, err := http.Post(ts.URL+"/api/v1/arena/vote", "application/json", bytes.NewReader(voteBody))
	if err != nil || vr.StatusCode != 200 {
		t.Fatalf("vote failed: err=%v status=%v", err, vr)
	}
	var reveal struct {
		Recorded bool               `json:"recorded"`
		RevealA  runstore.RunBundle `json:"reveal_a"`
		RevealB  runstore.RunBundle `json:"reveal_b"`
	}
	_ = json.NewDecoder(vr.Body).Decode(&reveal)
	_ = vr.Body.Close()
	if !reveal.Recorded || reveal.RevealA.Meta.User == "" || reveal.RevealB.Meta.Model == "" {
		t.Fatalf("expected full post-vote reveal, got %+v", reveal)
	}

	// 4. Leaderboard reflects full transparency (user + model + harness) & vote count
	lbResp, err := http.Get(ts.URL + "/api/v1/leaderboard?task=dusk-regatta")
	if err != nil {
		t.Fatal(err)
	}
	var lb struct {
		TotalVotes int                     `json:"total_votes"`
		Rows       []server.LeaderboardRow `json:"rows"`
	}
	_ = json.NewDecoder(lbResp.Body).Decode(&lb)
	_ = lbResp.Body.Close()
	if lb.TotalVotes != 1 || len(lb.Rows) != 2 {
		t.Fatalf("unexpected leaderboard: %+v", lb)
	}
	if lb.Rows[0].Rating <= lb.Rows[1].Rating {
		t.Fatalf("winner should outrank loser: %+v vs %+v", lb.Rows[0], lb.Rows[1])
	}

	// 5. Cloud submit round-trip into a second server instance
	cloudStore, _ := runstore.Open(t.TempDir())
	cloudSrv := server.New(server.Options{Store: cloudStore, AllowSubmit: true, SubmitToken: "tok-test"})
	defer cloudSrv.Close()
	cloudTS := httptest.NewServer(cloudSrv.Handler())
	defer cloudTS.Close()

	subRes, err := client.Submit(cloudTS.URL, "tok-test", reveal.RevealA)
	if err != nil || !subRes.OK {
		t.Fatalf("cloud submit failed: %v %+v", err, subRes)
	}
	cloudRuns, _ := cloudStore.List("dusk-regatta")
	if len(cloudRuns) != 1 || cloudRuns[0].Meta.User != reveal.RevealA.Meta.User {
		t.Fatalf("cloud run not stored cleanly: %+v", cloudRuns)
	}
}
