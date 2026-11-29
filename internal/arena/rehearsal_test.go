package arena

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"automagik.si/lmark/internal/rating"
)

type campaign struct {
	t      *testing.T
	dir    string
	close  time.Time
	base   time.Time
	offset atomic.Int64
	e      *engine
	cancel context.CancelFunc
	done   chan error
	url    string
	codes  map[string][]string
	rt     *http.Transport
}

func newCampaign(t *testing.T, media bool) *campaign {
	return startCampaign(t, t.TempDir(), media, 5*time.Hour)
}

func startCampaign(t *testing.T, dir string, media bool, duration time.Duration) *campaign {
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c := &campaign{t: t, dir: dir, base: time.Now(), close: time.Now().Add(duration)}
	if err := Init(c.dir, c.close, media); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(c.dir, "local-codes.json"))
	if err != nil || json.Unmarshal(data, &c.codes) != nil {
		t.Fatalf("read private rehearsal codes: %v", err)
	}
	c.start()
	t.Cleanup(c.stop)
	return c
}

func (c *campaign) start() {
	c.t.Helper()
	var err error
	c.e, err = openEngine(c.dir, c.now)
	if err != nil {
		c.t.Fatal(err)
	}
	c.e.random = rand.New(rand.NewPCG(33, 66)).IntN
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel, c.done = cancel, make(chan error, 1)
	ready := make(chan string, 1)
	go func() { c.done <- serve(ctx, c.e, 0, func(origin string) { ready <- origin }) }()
	select {
	case c.url = <-ready:
	case err := <-c.done:
		c.t.Fatalf("loopback startup: %v", err)
	}
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(filepath.Join(c.dir, "trust.pem"))
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		c.t.Fatalf("load local TLS trust: %v", err)
	}
	c.rt = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13},
		DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}
}

func (c *campaign) stop() {
	c.t.Helper()
	if c.cancel == nil {
		return
	}
	c.rt.CloseIdleConnections()
	c.cancel()
	if err := <-c.done; err != nil {
		c.t.Error(err)
	}
	if err := c.e.ledger.close(); err != nil {
		c.t.Error(err)
	}
	c.cancel = nil
}

func (c *campaign) now() time.Time { return c.base.Add(time.Duration(c.offset.Load())) }

func (c *campaign) elapse(d time.Duration) { c.offset.Add(int64(d)) }

type testVoter struct {
	c    *campaign
	http *http.Client
	csrf string
}

func (c *campaign) client() *testVoter {
	jar, _ := cookiejar.New(nil)
	return &testVoter{c: c, http: &http.Client{Jar: jar, Transport: c.rt, Timeout: 5 * time.Second}}
}

func (v *testVoter) request(method, path, origin string, payload any) (int, http.Header, []byte, error) {
	target := path
	if strings.HasPrefix(path, "/") {
		target = v.c.url + path
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Arena-CSRF", v.csrf)
	}
	req.Header.Set("X-Arena-Client", "shell")
	response, err := v.http.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	return response.StatusCode, response.Header, data, err
}

func (v *testVoter) post(path string, input any, status int, output any) []byte {
	v.c.t.Helper()
	got, _, b, err := v.request("POST", path, v.c.url, input)
	if err != nil || got != status {
		v.c.t.Fatalf("%s: got %d %s, want %d (%v)", path, got, b, status, err)
	}
	if output != nil {
		if err := json.Unmarshal(b, output); err != nil {
			v.c.t.Fatal(err)
		}
	}
	return b
}

func (v *testVoter) login(code string) http.Header {
	v.c.t.Helper()
	got, headers, b, err := v.request("POST", "/sessions", v.c.url, map[string]string{"code": code, "consent": notice})
	var session map[string]string
	if err != nil || got != 200 || json.Unmarshal(b, &session) != nil {
		v.c.t.Fatalf("login: %d %s (%v)", got, b, err)
	}
	v.csrf = session["csrf"]
	return headers
}

func (v *testVoter) draw() (pairResponse, assignment) {
	v.c.t.Helper()
	var result pairResponse
	body := v.post("/pairs", struct{}{}, 200, &result)
	if result.Handle == "" {
		return result, assignment{}
	}
	var keys map[string]any
	if err := json.Unmarshal(body, &keys); err != nil || len(keys) != 7 {
		v.c.t.Fatalf("unexpected pre-vote payload: %s", body)
	}
	for _, word := range []string{"Alpha", "Beta", "check", "reveal", "recording.webm"} {
		if bytes.Contains(body, []byte(word)) {
			v.c.t.Fatalf("pre-vote identity or join field in %s", body)
		}
	}
	v.c.e.mu.Lock()
	defer v.c.e.mu.Unlock()
	return result, *v.c.e.draws[result.Handle]
}

func (v *testVoter) observe(handle, side, action, next string, visible, focus, playing bool, status int) viewResponse {
	v.c.t.Helper()
	var out viewResponse
	v.post("/view", viewRequest{handle, side, action, next, playing, visible, focus}, status, &out)
	return out
}

func (v *testVoter) watch(handle string) {
	v.c.t.Helper()
	var last viewResponse
	for _, side := range []string{"A", "B"} {
		action := "start"
		if last.Continuation != "" {
			action = "update"
		}
		last = v.observe(handle, side, action, last.Continuation, true, true, true, 200)
		for range 6 {
			v.c.elapse(5 * time.Second)
			last = v.observe(handle, side, "update", last.Continuation, true, true, true, 200)
		}
	}
	if last.Seconds != [2]int{30, 30} {
		v.c.t.Fatalf("watch credit %v", last.Seconds)
	}
}

func voteInput(d assignment, outcome rating.Outcome) map[string]any {
	return map[string]any{"handle": d.Handle, "outcome": outcome}
}

func TestLoopbackCampaign(t *testing.T) {
	var c *campaign
	if dir := os.Getenv("LMARK_ARENA_EVIDENCE"); dir != "" {
		c = startCampaign(t, dir, true, 5*time.Hour)
	} else {
		c = newCampaign(t, true)
	}
	seenOrders := make(map[bool]int)
	outcomes := make(map[[2]string]int)
	cast := []rating.Outcome{rating.AWin, rating.BWin, rating.Tie, rating.BothBad, rating.BWin}
	for i := 1; i <= 24; i++ {
		v := c.client()
		label := fmt.Sprintf("%s-%02d", Synthetic, i)
		v.login(c.codes[label][0])
		for {
			pair, d := v.draw()
			if d.Handle == "" {
				break
			}
			if i == 1 && d.Position == 1 {
				assertIsolation(t, v, pair)
			}
			outcome := d.Check
			if d.Check == "" {
				key := pairKey(d.Runs[0], d.Runs[1])
				outcome = cast[outcomes[key]%len(cast)]
				outcomes[key]++
				reversed := d.Runs[0] != key[0]
				seenOrders[reversed]++
				if reversed && outcome == rating.AWin {
					outcome = rating.BWin
				} else if reversed && outcome == rating.BWin {
					outcome = rating.AWin
				}
			}
			v.watch(d.Handle)
			var result voteResponse
			v.post("/votes", voteInput(d, outcome), 200, &result)
			if result.Receipt == "" || result.Reveal[0] == result.Reveal[1] {
				t.Fatalf("unexpected committed vote response: %+v", result)
			}
		}
		v.post("/sessions/close", struct{}{}, 200, nil)
	}
	if len(seenOrders) != 2 || len(outcomes) != 4 {
		t.Fatalf("incomplete ordinary campaign: orders=%v pairs=%v", seenOrders, outcomes)
	}
	public := c.client()
	public.login(c.codes["synthetic-public-01"][0])
	for {
		_, d := public.draw()
		if d.Handle == "" {
			break
		}
		public.watch(d.Handle)
		if d.Check == "" {
			d.Check = rating.Tie
		}
		public.post("/votes", voteInput(d, d.Check), 200, nil)
	}
	public.post("/sessions/close", struct{}{}, 200, nil)

	c.elapse(c.close.Sub(c.now()) - time.Minute)
	owner := c.client()
	owner.login(c.codes["owner-01"][0])
	status, _, data, err := owner.request("GET", "/boards", "", nil)
	if err != nil || status != 200 || bytes.Contains(data, []byte("a1")) {
		t.Fatalf("owner boards: %d %s %v", status, data, err)
	}
	c.elapse(2 * time.Minute)
	owner.post("/pairs", struct{}{}, 403, nil)
	c.e.mu.Lock()
	syn, pub, own := *c.e.latest(Synthetic), *c.e.latest(Public), *c.e.latest(Owner)
	c.e.mu.Unlock()
	if syn.Result.Totals.Total() != seenOrders[true]+seenOrders[false] || pub.Result.Totals.Total() == 0 ||
		own.Result.Totals.Total() != 0 || syn.Result.Systems.Pending != "" || syn.Result.Runs.Pending != "" ||
		syn.Result.Controlled.Pending != "" || syn.Result.Sufficiency.Passed || !syn.Policy.AtClosingCut ||
		syn.Result.Totals.BothBad == 0 || syn.Result.Totals.Ties == 0 {
		t.Fatalf("incomplete synthetic cuts: validated=%+v public=%+v owner=%+v", syn.Result, pub.Result, own.Result)
	}
	c.stop()
	replayed, err := Refit(c.dir, syn.ID, true)
	if err != nil || !reflect.DeepEqual(replayed, syn) {
		t.Fatalf("cut replay: %v", err)
	}
	t.Logf("cut=%s counted=%+v distinct=%v orders=%v public=%d owner=%d checks=%d/%d",
		syn.ID, syn.Result.Totals, syn.Input.DistinctVoters, seenOrders, pub.Result.Totals.Total(),
		own.Result.Totals.Total(), syn.Metrics.CorrectChecks, syn.Metrics.Checks)
	t.Logf("raw system=%+v controlled system=%+v LOC=%+v UI=%+v decision5=%v half-width=%.9f digest=%s",
		syn.Result.Systems.Rows, syn.Result.Controlled.Rows, syn.Result.Controlled.LOC,
		syn.Result.Controlled.UI, syn.Result.Sufficiency.Failed, *syn.Result.Sufficiency.LargestHalfWidth, syn.Digest)

}

func assertIsolation(t *testing.T, v *testVoter, pair pairResponse) {
	t.Helper()
	status, headers, shell, err := v.request("GET", "/", "", nil)
	if err != nil || status != 200 || !strings.Contains(headers.Get("Content-Security-Policy"),
		"frame-src "+originOf(pair.A)+" "+originOf(pair.B)) || !bytes.Contains(shell, []byte("sandbox', 'allow-scripts'")) {
		t.Fatalf("trusted shell headers: %d %v (%v)", status, headers, err)
	}
	for _, side := range []string{pair.A, pair.B} {
		status, headers, body, err := v.request("GET", side, "", nil)
		policy := headers.Get("Content-Security-Policy")
		for _, expected := range []string{"connect-src 'none'", "form-action 'none'", "sandbox allow-scripts",
			"frame-ancestors " + v.c.url, "media-src " + originOf(side), "script-src 'sha256-"} {
			if !strings.Contains(policy, expected) {
				t.Fatalf("output CSP missing %s: %s", expected, policy)
			}
		}
		if status != 200 || err != nil || !bytes.Contains(body, []byte("recording.webm")) ||
			headers.Get("Set-Cookie") != "" || headers.Get("Access-Control-Allow-Origin") != "" ||
			headers.Get("Referrer-Policy") != "no-referrer" || headers.Get("X-Content-Type-Options") != "nosniff" ||
			strings.Contains(policy, "allow-same-origin") {
			t.Fatalf("unexpected output document: %d %v (%v)", status, headers, err)
		}
		status, headers, data, err := v.request("GET", strings.TrimSuffix(side, "index.html")+"recording.webm", "", nil)
		if status != 200 || err != nil || headers.Get("Content-Type") != "video/webm" ||
			(!bytes.Equal(data, []byte(one)) && !bytes.Equal(data, []byte(two))) {
			t.Fatalf("recording did not match exact inventoried bytes: %d %v", status, err)
		}
		for _, path := range []string{"", "private.json", "index.html?extra=1", "%69ndex.html", "../index.html"} {
			status, _, _, err := v.request("GET", strings.TrimSuffix(side, "index.html")+path, "", nil)
			if status != 404 || err != nil {
				t.Fatalf("output path %q: %d %v", path, status, err)
			}
		}
	}
	foreign := originOf(pair.A)
	for _, origin := range []string{foreign, "null", ""} {
		code, headers, body, err := v.request("POST", "/pairs", origin, struct{}{})
		if err != nil || code != 403 || headers.Get("Access-Control-Allow-Origin") != "" || bytes.Contains(body, []byte(pair.Handle)) {
			t.Fatalf("cross-origin write from %q: %d %s %v", origin, code, body, err)
		}
	}
	req, _ := http.NewRequest("OPTIONS", v.c.url+"/pairs", nil)
	req.Header.Set("Origin", foreign)
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := v.http.Do(req)
	if err != nil || resp.StatusCode != 405 || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cross-origin preflight: %v %v", resp, err)
	}
	resp.Body.Close()
	// Exercise the server's rejection independently of browser CSP.
	req, _ = http.NewRequest("GET", v.c.url+"/session", nil)
	req.Header.Set("Origin", "null")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err = v.http.Do(req)
	if err != nil || resp.StatusCode != 403 || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cross-origin session read: %v %v", resp, err)
	}
	resp.Body.Close()

	unissued := strings.Replace(pair.A, "/s/", "/s/unknown", 1)
	status, _, _, err = v.request("GET", unissued, "", nil)
	if status != 404 || err != nil {
		t.Fatalf("unissued output handle: %d %v", status, err)
	}
	wrongHost := strings.Replace(pair.A, originOf(pair.A), originOf(pair.B), 1)
	status, _, _, err = v.request("GET", wrongHost, "", nil)
	if status != 404 || err != nil {
		t.Fatalf("output handle on wrong host: %d %v", status, err)
	}
	t.Log("HTTPS isolation: pinned assets on separate hosts, restricted paths, and foreign/opaque requests denied")
}

func originOf(addr string) string {
	u, _ := url.Parse(addr)
	return u.Scheme + "://" + u.Host
}

func TestTimingAndConcurrentReplay(t *testing.T) {
	c := newCampaign(t, true)
	v := c.client()
	creds := c.codes["owner-01"]
	v.post("/sessions", map[string]string{"code": creds[0]}, 403, nil)
	headers := v.login(creds[0])
	for _, value := range headers.Values("Set-Cookie") {
		if strings.Contains(value, "Domain") || !strings.Contains(value, "Secure") ||
			!strings.Contains(value, "HttpOnly") || !strings.Contains(value, "SameSite=Strict") {
			t.Fatalf("unexpected cookie scope: %q", value)
		}
	}
	v.post("/sessions", map[string]string{"code": creds[0], "consent": notice}, 403, nil)
	pair, d := v.draw()
	again, _ := v.draw()
	if again.Handle != pair.Handle || again.A != pair.A {
		t.Fatal("second draw replaced reservation")
	}
	next := v.observe(d.Handle, "A", "start", "", true, true, true, 200)
	v.observe(d.Handle, "B", "start", "", true, true, true, 409)
	c.elapse(5 * time.Second)
	before := next
	next = v.observe(d.Handle, "A", "update", next.Continuation, true, true, true, 200)
	v.observe(d.Handle, "A", "update", before.Continuation, true, true, true, 409)
	c.elapse(5 * time.Second)
	next = v.observe(d.Handle, "A", "update", next.Continuation, false, true, true, 200)
	c.elapse(5 * time.Second)
	next = v.observe(d.Handle, "A", "update", next.Continuation, true, true, true, 200)
	c.elapse(11 * time.Second)
	next = v.observe(d.Handle, "A", "update", next.Continuation, true, true, true, 200)
	if next.Seconds != [2]int{5, 0} {
		t.Fatalf("gap/visibility/replay credited: %v", next.Seconds)
	}
	v.post("/votes", voteInput(d, rating.AWin), 409, nil)
	c.elapse(11 * time.Second)
	c.stop()
	c.start()
	v.http.Transport = c.rt
	// A new test listener uses a new port, but the host-only cookie stays
	// bound to the same trusted loopback host.
	v.observe(d.Handle, "A", "update", next.Continuation, true, true, true, 409)
	resumed := v.observe(d.Handle, "A", "start", "", true, true, true, 200)
	if resumed.Seconds != [2]int{5, 0} {
		t.Fatalf("restart lost earned credit or added a gap: %v", resumed.Seconds)
	}
	for range 5 {
		c.elapse(5 * time.Second)
		resumed = v.observe(d.Handle, "A", "update", resumed.Continuation, true, true, true, 200)
	}
	if resumed.Seconds != [2]int{30, 0} {
		t.Fatalf("one-sided credit: %v", resumed.Seconds)
	}
	v.post("/votes", voteInput(d, rating.AWin), 409, nil)
	c.elapse(11 * time.Second)
	v.watch(d.Handle)
	pick := d.Check
	if pick == "" {
		pick = rating.BothBad
	}
	var wg sync.WaitGroup
	replies := make(chan string, 2)
	for range 2 {
		wg.Go(func() {
			status, _, body, err := v.request("POST", "/votes", c.url, voteInput(d, pick))
			if err != nil || status != 200 {
				t.Errorf("concurrent vote: %d %s %v", status, body, err)
			}
			replies <- string(body)
		})
	}
	wg.Wait()
	a, b := <-replies, <-replies
	if a != b || !strings.Contains(a, "reveal") {
		t.Fatal("identical double-submit failed receipt recovery")
	}
	other := rating.Tie
	if pick == other {
		other = rating.AWin
	}
	v.post("/votes", voteInput(d, other), 409, nil)
	c.e.mu.Lock()
	votes := 0
	for _, x := range c.e.entries {
		if x.Kind == "vote" && x.ID == d.Handle {
			votes++
		}
	}
	c.e.mu.Unlock()
	if votes != 1 {
		t.Fatalf("wanted one durable vote, got %d", votes)
	}
	v.login(creds[1])
	v.post("/votes", voteInput(d, pick), 409, nil)
	_, otherDraw := v.draw()
	if pairKey(otherDraw.Runs[0], otherDraw.Runs[1]) == pairKey(d.Runs[0], d.Runs[1]) {
		t.Fatal("recovered credential redrew an exposed pair")
	}
	t.Log("5 seconds credited after rejected overlap/replay, hidden observation and overlong gap; reconnect kept earned credit and rejected stale continuation; one durable vote after concurrent retries")
}

func TestQualityRateAndRetirement(t *testing.T) {
	c := newCampaign(t, true)
	// Pin slot 4 and natural side order for the deliberately wrong control.
	c.e.mu.Lock()
	c.e.random = func(n int) int {
		if n == 4 {
			return 3
		}
		return 0
	}
	c.e.mu.Unlock()
	bad := c.client()
	bad.login(c.codes["synthetic-validated-01"][0])
	ordinary, checks := 0, 0
	for {
		_, d := bad.draw()
		if d.Handle == "" {
			break
		}
		bad.watch(d.Handle)
		outcome := rating.Tie
		if d.Check == "" {
			ordinary++
		} else {
			checks++
		}
		bad.post("/votes", voteInput(d, outcome), 200, nil)
	}
	bad.post("/sessions/close", struct{}{}, 200, nil)
	c.e.mu.Lock()
	purgedInput, m, excluded, err := c.e.aggregate(Synthetic)
	c.e.mu.Unlock()
	if err != nil || len(purgedInput.Pairs) != 0 || ordinary == 0 || checks != 1 || m.Purged != 1 ||
		excluded["purged"] != ordinary {
		t.Fatalf("wrong check did not purge earlier ballots: %d %d %v %+v %v", ordinary, checks, excluded, m, err)
	}

	// 30 independent people share the browser's first-party device cookie.
	// Only the device bucket can block person 31.
	shared := c.client()
	var previous string
	for i := 1; i <= 31; i++ {
		shared.login(c.codes[fmt.Sprintf("synthetic-public-%02d", i)][0])
		if i == 31 {
			status, headers, _, err := shared.request("POST", "/pairs", c.url, struct{}{})
			if err != nil || status != 429 || headers.Get("Retry-After") != "3600" {
				t.Fatalf("rolling device limiter: %d %v %v", status, headers, err)
			}
			break
		}
		pair, _ := shared.draw()
		if pair.Handle == previous || pair.Handle == "" {
			t.Fatal("limited request charged an existing reservation")
		}
		previous = pair.Handle
		shared.post("/pairs/skip", map[string]string{"handle": pair.Handle}, 200, nil)
		shared.post("/sessions/close", struct{}{}, 200, nil)
	}
	c.elapse(time.Hour)
	shared.login(c.codes["synthetic-public-31"][1])
	_, expired := shared.draw()
	c.elapse(16 * time.Minute)
	shared.post("/view", viewRequest{Handle: expired.Handle, Side: "A", Action: "start"}, 409, nil)
	c.e.mu.Lock()
	ended := c.e.draws[expired.Handle].Ended
	c.e.mu.Unlock()
	if ended != "expired" {
		t.Fatalf("expired assignment state: %q", ended)
	}

	good := c.client()
	good.login(c.codes["synthetic-validated-02"][0])
	var sid string
	for {
		_, d := good.draw()
		if d.Handle == "" {
			break
		}
		sid = d.Session
		good.watch(d.Handle)
		r := d.Check
		if r == "" {
			r = rating.Tie
		}
		good.post("/votes", voteInput(d, r), 200, nil)
	}
	good.post("/sessions/close", struct{}{}, 200, nil)
	c.e.mu.Lock()
	old := *c.e.latest(Synthetic)
	person := c.e.sessions[sid].Person
	c.e.mu.Unlock()
	good.post("/consent/withdraw", struct{}{}, 200, nil)
	good.post("/sessions", map[string]string{"code": c.codes["synthetic-validated-02"][1], "consent": notice}, 403, nil)
	c.e.mu.Lock()
	correction := *c.e.latest(Synthetic)
	leak := slices.ContainsFunc(c.e.entries, func(x event) bool { return x.Person == person })
	c.e.mu.Unlock()
	if correction.Previous != old.ID || !slices.Contains(correction.Supersedes, old.ID) ||
		correction.Result.Totals.Total() != 0 || leak {
		t.Fatalf("withdrawal failed: correction=%+v remaining link=%t", correction, leak)
	}
	c.stop()
	repro, err := Refit(c.dir, old.ID, false)
	if err != nil || repro.Digest != old.Digest {
		t.Fatalf("historical aggregate refit: %v", err)
	}
	c.elapse(c.close.Add(retention).Sub(c.now()) + time.Second)
	retired, err := openEngine(c.dir, c.now)
	if err != nil {
		t.Fatal(err)
	}
	defer retired.ledger.close()
	if !retired.retired || len(retired.identities) != 0 || len(retired.sessions) != 0 ||
		len(retired.draws) != 0 || len(retired.debits) != 0 || len(retired.cuts) == 0 {
		t.Fatal("retirement failed to preserve only aggregate cut evidence")
	}
	for _, x := range retired.entries {
		if x.Person != "" {
			t.Fatal("linkable record survived the retention deadline")
		}
	}
	t.Logf("wrong control purged %d earlier votes; device issue 31 returned 429; assignment expiry and withdrawal correction held; linkable records retired", ordinary)
}

func TestWithheldAndSkippedCheck(t *testing.T) {
	c := newCampaign(t, false)
	v := c.client()
	v.login(c.codes["owner-01"][0])
	response, d := v.draw()
	if d.Handle != "" || response.Reason != withheld || response.A != "" || response.B != "" {
		t.Fatalf("withheld view assigned a ballot: %+v", response)
	}
	v.post("/votes", voteInput(d, rating.Tie), 409, nil)

	skipped := newCampaign(t, true)
	skipped.e.mu.Lock()
	skipped.e.random = func(int) int { return 0 }
	skipped.e.mu.Unlock()
	v = skipped.client()
	v.login(skipped.codes["synthetic-validated-01"][0])
	pair, d := v.draw()
	if d.Check == "" {
		t.Fatal("missing control fixture")
	}
	v.post("/pairs/skip", map[string]string{"handle": pair.Handle}, 200, nil)
	_, d = v.draw()
	if d.Check != "" || d.Handle == "" {
		t.Fatal("missing ordinary fixture")
	}
	v.watch(d.Handle)
	v.post("/votes", voteInput(d, rating.Tie), 200, nil)
	skipped.elapse(16 * time.Minute)
	v.post("/pairs", struct{}{}, 200, nil)
	skipped.e.mu.Lock()
	defer skipped.e.mu.Unlock()
	if skipped.e.sessions[d.Session].Status != "ineligible" {
		t.Fatal("idle closure counted a session with a skipped assigned check")
	}
	t.Log("withheld media omitted handles and links; an assigned skipped check made the idle session ineligible")
}

func TestOutputDigestAndCookieBoundary(t *testing.T) {
	c := newCampaign(t, true)
	v := c.client()
	v.login(c.codes["owner-01"][0])
	pair, _ := v.draw()
	a, _ := url.Parse(pair.A)
	b, _ := url.Parse(pair.B)
	if len(v.http.Jar.Cookies(a)) != 0 || len(v.http.Jar.Cookies(b)) != 0 {
		t.Fatal("trusted cookies reached an output origin")
	}
	for _, side := range []string{pair.A, pair.B} {
		status, _, _, err := v.request("POST", side, c.url, struct{}{})
		if err != nil || status != 404 {
			t.Fatalf("output write: %d %v", status, err)
		}
	}
	asset := newAsset("video/webm", one)
	asset.body = two
	writer := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", pair.A, nil)
	asset.serve(writer, req)
	if writer.Code != 503 || strings.Contains(writer.Body.String(), asset.body) {
		t.Fatal("changed asset escaped its digest check")
	}
}

func TestDatedCutAndOwnerReview(t *testing.T) {
	c := startCampaign(t, t.TempDir(), true, 48*time.Hour)
	var receipts []string
	for i := 1; i <= 2; i++ {
		v := c.client()
		v.login(c.codes[fmt.Sprintf("synthetic-validated-%02d", i)][0])
		for {
			_, d := v.draw()
			if d.Handle == "" {
				break
			}
			v.watch(d.Handle)
			pick := d.Check
			if pick == "" {
				pick = rating.Tie
			}
			v.post("/votes", voteInput(d, pick), 200, nil)
		}
		var result struct{ Receipt string }
		v.post("/sessions/close", struct{}{}, 200, &result)
		receipts = append(receipts, result.Receipt)
	}
	firstDayEnd := utcMidnightAfter(c.now())
	c.elapse(firstDayEnd.Sub(c.now()) + time.Second)
	owner := c.client()
	owner.login(c.codes["owner-01"][0])
	c.e.mu.Lock()
	old := *c.e.latest(Synthetic)
	c.e.mu.Unlock()
	if old.Reason != "UTC day end" || !old.At.Equal(firstDayEnd.Add(-time.Nanosecond)) {
		t.Fatalf("UTC cut timestamp: %s %s", old.Reason, old.At)
	}
	c.stop()
	e, err := openEngine(c.dir, c.now)
	if err != nil {
		t.Fatal(err)
	}
	// Interrupt after the revocation transaction, before the correction cut.
	for _, s := range e.sessions {
		if s.Receipt == receipts[0] {
			err = e.commit(event{At: c.now(), Kind: "revoke", ID: s.ID, Person: s.Person,
				Status: "revoked", Session: &session{Receipt: token()}})
			break
		}
	}
	if closeErr := e.ledger.close(); err != nil || closeErr != nil {
		t.Fatalf("revocation transaction: %v %v", err, closeErr)
	}
	c.start()
	owner.http.Transport = c.rt
	c.e.mu.Lock()
	corrected := *c.e.latest(Synthetic)
	c.e.mu.Unlock()
	if corrected.Previous != old.ID || corrected.Reason != "session revoked" ||
		!slices.Contains(corrected.Supersedes, old.ID) ||
		corrected.Result.Totals.Total() >= old.Result.Totals.Total() {
		t.Fatalf("recorded revocation not recut during recovery: %+v", corrected)
	}
	status, _, body, err := owner.request("GET", "/boards/"+old.ID, "", nil)
	if err != nil || status != 200 || !bytes.Contains(body, []byte(corrected.ID)) ||
		!bytes.Contains(body, []byte(old.ID)) {
		t.Fatalf("old board link: %d %s %v", status, body, err)
	}
	t.Logf("UTC day-end cut %s retained its permalink after correction %s", old.ID, corrected.ID)
}
