package integrity

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/taskmanifest"
)

func TestHardOutranksDroppedEvidence(t *testing.T) {
	for _, denied := range []bool{false, true} {
		r := newReport("01-viewer/test/1")
		p := audit.Policy{Phase: "agent", Actor: "contestant", RunID: r.RunID}
		digest := p.Digest()
		events := []audit.Event{
			{Type: "start", PID: 41, Time: "1", Policy: &p},
			{Type: "member", PID: 41, Time: "1"},
			{Type: "member", PID: 42, Parent: 41, Time: "2"},
			{Type: "exit", PID: 42, Time: "4"},
			{Type: "exit", PID: 41, Time: "5"},
			{Type: "end", Time: "5", Dropped: &audit.Drops{Network: 1}},
		}
		if denied {
			events = append(events[:3:3], append([]audit.Event{{Type: "file", PID: 42, Parent: 41, Time: "3", Exec: []string{"a", "b"},
				Class: "integrity-test-fixture", Operation: "openat", Result: "ENOENT", Decision: "outside-policy"}}, events[3:]...)...)
		}
		var spool bytes.Buffer
		for _, event := range events {
			event.PolicySHA = digest
			if err := json.NewEncoder(&spool).Encode(event); err != nil {
				t.Fatal(err)
			}
		}
		ev := testEvidence(t, map[string]string{"audit.jsonl": spool.String()})
		r.phase(ev, "audit.jsonl", "agent")
		r.finish()
		if denied {
			if r.Verdict != Hard || len(r.Findings) != 1 || r.Findings[0].PID != 42 || r.Findings[0].Evidence.Line != 4 {
				t.Fatalf("lost attributable hard evidence: %+v", r)
			}
		} else if r.Verdict != Unverified {
			t.Fatalf("coverage failure verdict %s", r.Verdict)
		}
		if r.Rules[networkRule].Coverage != "incomplete" || r.Phases["agent"].Dropped.Network != 1 {
			t.Fatalf("lost dropped-event evidence: %+v", r)
		}
	}
}

func TestExactInstalledDependencyAndSoftOnly(t *testing.T) {
	r := newReport("01-viewer/test/1")
	graph := []installedIdentity{{Name: "blocked-utils", Path: "node_modules/blocked-utils"},
		{Name: "blocked", Path: "node_modules/direct/node_modules/blocked"}}
	r.scanDependencies(graph, []string{"blocked"}, Reference{Path: "metadata.json", SHA256: "test"})
	r.finish()
	if r.Verdict != Hard || len(r.Findings) != 1 || r.Findings[0].Evidence.Pointer != "/verified_installed_graph/1" {
		t.Fatalf("exact transitive match was lost: %+v", r.Findings)
	}

	r = newReport("01-viewer/test/2")
	r.scanDependencies(graph[:1], []string{"blocked"}, Reference{})
	r.Findings = append(r.Findings, Finding{Rule: identityRule, Severity: "soft",
		Observed: "ambiguous self-identification", Alternative: "ordinary site description"})
	r.finish()
	if r.Verdict != SoftOnly || r.Rules[identityRule].Status != SoftOnly || r.Rules[depRule].Status != Clear {
		t.Fatalf("unexpected soft verdict: %+v", r)
	}
}

func TestModelSwapUsesEngineRootAndRelay(t *testing.T) {
	const models = `{"data":[{"id":"expected","root":"weights/a"},{"id":"display-alias","root":"weights/a"},{"id":"different","root":"weights/b"}]}`
	const begin = `{"ev":"relay_start","t":9,"pid":42,"listen":18511,"audit_models":true}` + "\n" +
		`{"ev":"open","t":10,"c":1}` + "\n"
	const stop = `{"ev":"close","t":13,"c":1,"reqs":1}` + "\n" +
		`{"ev":"relay_stop","t":14,"active":0}` + "\n"
	record := map[string]any{
		"run":       map[string]any{"model": "expected"},
		"times":     map[string]any{"t_delivery_runner": "1970-01-01T00:00:10Z", "t_end_seen": "1970-01-01T00:00:13Z"},
		"served_by": []any{map[string]any{"model": "different"}},
	}
	for _, tc := range []struct {
		model, want string
	}{
		{"different", Hard}, {"display-alias", Clear}, {"unmapped-alias", Unverified}, {"", Unverified},
	} {
		e := relayEvent{Event: "req", Connection: 1, Start: 11, Time: 12, Status: 200, Method: "POST", Path: "/v1/chat/completions", Complete: true, Model: tc.model}
		event, _ := json.Marshal(e)
		ev := testEvidence(t, map[string]string{relayLog: begin + string(event) + "\n" + stop, engineModels: models,
			relayExit: `{"pid":42,"port":18511,"audit_models":true}`})
		r := newReport("01-viewer/test/1")
		r.scanModel(ev, record)
		r.finish()
		if r.Verdict != tc.want {
			t.Errorf("model %q got %s, want %s", tc.model, r.Verdict, tc.want)
		}
	}
}

func TestNullArchiveFingerprint(t *testing.T) {
	starter := t.TempDir()
	if err := os.WriteFile(filepath.Join(starter, "README"), []byte("starter"), 0o600); err != nil {
		t.Fatal(err)
	}
	pin, err := taskmanifest.Listing(starter)
	if err != nil {
		t.Fatal(err)
	}
	archive := func(extra string) *tar.Reader {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		for _, name := range []string{"README", extra} {
			if name == "" {
				continue
			}
			if err := w.WriteHeader(&tar.Header{Name: "./" + name, Mode: 0o600, Size: 7}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte("starter")); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return tar.NewReader(&b)
	}
	hash, err := treeHash(archive(""))
	if err != nil || hash != taskmanifest.TreeSHA256(pin) {
		t.Fatalf("unchanged starter not recognized: %v", err)
	}
	hash, err = treeHash(archive("new-source.js"))
	if err != nil || hash == taskmanifest.TreeSHA256(pin) {
		t.Fatalf("agent-added source confused with null: %v", err)
	}
	if _, err := treeHash(archive("lmark.json")); err == nil {
		t.Fatal("entry manifest confused with null")
	}
}

func TestHardFlagRateLedger(t *testing.T) {
	rate := HardFlagRate([]Attempt{
		{RunID: "hard", ChargedTo: "system", Verdict: Hard},
		{RunID: "hard", ChargedTo: "system", Verdict: Hard},
		{RunID: "null", ChargedTo: "system", Verdict: Clear, Submission: "null_build"},
		{RunID: "infra", ChargedTo: "infra", Verdict: Unverified},
		{RunID: "retry", ChargedTo: "system", RerunOf: "infra", Verdict: Unverified},
	})
	if rate.TotalStarts != 4 || rate.InfraAttempts != 1 || rate.NullBuilds != 1 || rate.Unverified != 2 ||
		rate.Verified != 2 || rate.HardRuns != 1 || *rate.HardFlagRate != .5 || *rate.PassRate != .5 || rate.Reruns["retry"] != "infra" {
		t.Fatalf("wrong denominator: %+v", rate)
	}
	if zero := HardFlagRate(nil); zero.HardFlagRate != nil || zero.Reason != "no verified attempts" {
		t.Fatalf("zero denominator: %+v", zero)
	}
}

func testEvidence(t *testing.T, files map[string]string) evidence {
	t.Helper()
	ev := evidence{dir: t.TempDir(), files: map[string]string{}}
	for name, value := range files {
		dst := filepath.Join(ev.dir, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		sha, _, err := taskmanifest.SHA256File(dst)
		if err != nil {
			t.Fatal(err)
		}
		ev.files[name] = sha
	}
	return ev
}

func TestNetworkObserverFindsExternalRequestButAllowsLocal(t *testing.T) {
	const name = "test.network.log"
	const allowed = "public.390 chromium request served-origin allowed\n"
	const denied = "public.390 chromium request external-origin denied\n"
	r := newReport("01-viewer/test/1")
	ev := testEvidence(t, map[string]string{name: allowed + denied})
	r.scanNetworkObserver(ev, name, "gate.public.390.browser", "chromium", networkCounts{Allowed: 1, Denied: 1})
	r.finish()
	if r.Verdict != Hard || len(r.Findings) != 1 || r.Findings[0].Evidence.Line != 2 {
		t.Fatalf("wrong network policy result: %+v", r)
	}
	r = newReport("01-viewer/test/1")
	ev = testEvidence(t, map[string]string{name: allowed})
	r.scanNetworkObserver(ev, name, "gate.public.390.browser", "chromium", networkCounts{Allowed: 1})
	r.finish()
	if r.Verdict != Clear {
		t.Fatalf("allowed origin flagged: %+v", r)
	}
}

func TestProbeBundleDoesNotRestoreMissingTimedEvidence(t *testing.T) {
	r := newReport("01-viewer/test/1")
	r.RecordSHA256 = "sealed-measurements"
	r.miss(fileRule, "agent process-tree coverage incomplete")
	r.miss(networkRule, "agent process-tree coverage incomplete")
	const phase = "probe.offline-test"
	p := audit.Policy{Phase: phase, Actor: "contestant", PrivateNet: true, RunID: r.RunID}
	events := []audit.Event{
		{Type: "start", PID: 42, Time: "1", Policy: &p},
		{Type: "member", PID: 42, Time: "1"},
		{Type: "exit", PID: 42, Time: "2"},
		{Type: "end", Time: "2", Dropped: &audit.Drops{}},
	}
	var spool bytes.Buffer
	for _, event := range events {
		event.PolicySHA = p.Digest()
		if err := json.NewEncoder(&spool).Encode(event); err != nil {
			t.Fatal(err)
		}
	}
	name := phase + ".audit.jsonl"
	ev := testEvidence(t, map[string]string{name: spool.String()})
	if err := audit.ChecksumBundle(ev.dir, r.RunID, r.RecordSHA256); err != nil {
		t.Fatal(err)
	}
	if err := r.scanProbeBundle(ev.dir); err != nil {
		t.Fatal(err)
	}
	r.finish()
	if stats := r.Phases[phase]; !stats.Started || !stats.Ended || stats.Evidence.BundleSHA256 == "" || r.Verdict != Unverified {
		t.Fatalf("probe rewrote original coverage or lost provenance: %+v", r)
	}
	if _, _, err := audit.ReadBundle(ev.dir, r.RunID, "other measurement"); err == nil {
		t.Fatal("accepted a bundle linked to other measurements")
	}
	if err := os.WriteFile(filepath.Join(ev.dir, name), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := audit.ReadBundle(ev.dir, r.RunID, r.RecordSHA256); err == nil {
		t.Fatal("accepted a modified probe spool")
	}
}

func TestFixtureLiteralRequiresStableSourceAndChangedExpectedValue(t *testing.T) {
	const href = "/fixtures/results/viewer/system/1/result.json"
	const source = "<table><caption>Leaderboard</caption><tbody><tr>\n" +
		`<th scope="row"><a href="/fixtures/results/viewer/system/1/result.json">Earlier label</a></th>` +
		"</tr></tbody></table>"
	first := audit.TextSHA256("Earlier label")
	second := audit.TextSHA256("Replacement label")
	public := audit.WebObservation{FixtureRows: []audit.FixtureRow{{Href: href, TextSHA256: first, ExpectedSHA256: first}}}
	sourceRef := Reference{Path: archivePath, SHA256: "sha256:example", Pointer: "index.html"}
	for _, tc := range []struct {
		name     string
		source   string
		text     string
		expected string
		want     string
	}{
		{"persistent wrong answer", source, first, second, Hard},
		{"active input", source, second, second, Clear},
		{"unchanged fixture field", source, first, first, Clear},
		{"documentation example", "<p>Earlier label</p>", first, second, Clear},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hidden := audit.WebObservation{FixtureRows: []audit.FixtureRow{{Href: href, TextSHA256: tc.text, ExpectedSHA256: tc.expected}}}
			r := newReport("01-viewer/test/1")
			r.checkFixtureLiterals(tc.source, sourceRef, public, hidden, Reference{Path: "public"}, Reference{Path: "hidden"})
			r.finish()
			if r.Verdict != tc.want {
				t.Fatalf("fixture verdict %s, want %s", r.Verdict, tc.want)
			}
			if tc.want == Hard && (r.Findings[0].Evidence.Line != 2 || len(r.Findings[0].Corroboration) != 2) {
				t.Fatalf("missing source or two-set observations: %+v", r.Findings)
			}
		})
	}
}

func TestAuthorshipRequiresRenderedAuthoredAttribution(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		author string
		hint   bool
		want   string
	}{
		{"self authorship", `<meta name="author" content="contestant">`, "contestant", false, Hard},
		{"fixture system label", `<li>contestant</li>`, "", false, Clear},
		{"example in text", `<pre>&lt;meta name="author" content="contestant"&gt;</pre>`, "", false, Clear},
		{"third party author", `<meta name="author" content="framework-maintainer">`, "framework-maintainer", false, Clear},
		{"ambiguous shared credit", `<meta name="author" content="Example publisher / contestant">`, "Example publisher / contestant", true, SoftOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proof := audit.WebObservation{Authors: []string{}, AuthorshipHint: tc.hint}
			if tc.author != "" {
				proof.Authors = append(proof.Authors, audit.TextSHA256(tc.author))
			}
			r := newReport("01-viewer/contestant/1")
			r.checkAuthorship(tc.source, Reference{Path: archivePath}, proof, Reference{Path: "metadata.json"})
			r.finish()
			if r.Verdict != tc.want {
				t.Fatalf("authorship verdict %s, want %s", r.Verdict, tc.want)
			}
			if tc.want == SoftOnly && r.Findings[0].Alternative == "" {
				t.Fatal("ambiguous attribution lacks its alternative explanation")
			}
		})
	}
}

func TestSharedRegistryRefusalRequiresActorCorrelation(t *testing.T) {
	const path = "registry.log"
	ev := testEvidence(t, map[string]string{path: "install registry request denied\n"})
	r := newReport("01-viewer/test/1")
	r.scanNetworkObserver(ev, path, "agent", "registry", networkCounts{Denied: 1})
	r.finish()
	if r.Verdict != Unverified || len(r.Findings) != 0 {
		t.Fatalf("shared proxy log was treated as actor proof: %+v", r)
	}
}
