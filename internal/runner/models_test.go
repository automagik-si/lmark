package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"automagik.si/lmark/internal/endstate"
	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/internal/schema"
	"automagik.si/lmark/internal/serving"
)

func TestRecordServingKeepsSystemKeyWhenRelayDrops(t *testing.T) {
	dir := t.TempDir()
	const prepare = `{"object":"list","data":[{"id":"inkling","root":"checkpoint","max_model_len":262144,"created":1,"permission":[{"id":"modelperm-1","created":1,"allow_sampling":true}]}]}`
	const matchingEnd = `{"object":"list","data":[{"id":"inkling","root":"checkpoint","max_model_len":262144,"created":2,"permission":[{"id":"modelperm-2","created":2,"allow_sampling":true}]}]}`
	writeSnapshot := func(dir, path, payload string) {
		t.Helper()
		if err := writeJSON(filepath.Join(dir, path), cfgOf(t, payload)); err != nil {
			t.Fatal(err)
		}
	}
	buildKey := func(dir, capturedIssue string) (string, string) {
		t.Helper()
		var missing serving.Missing
		block, err := recordServing(dir, serving.Facts{}, capturedIssue, &missing)
		if err != nil {
			t.Fatal(err)
		}
		if block["max_model_len"] != int64(262144) || block["checkpoint"] != "checkpoint" {
			t.Fatalf("serving block lost prepare metadata: max_model_len=%v, checkpoint=%v", block["max_model_len"], block["checkpoint"])
		}
		k, err := keys.Compute(map[string]any{
			"versions": map[string]any{"task_version": "smoke"},
			"run":      map[string]any{"model": "inkling"},
			"serving":  block,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range missing.Entries {
			if entry["field"] == "serving.models_endpoint" {
				return k.System, entry["reason"].(string)
			}
		}
		return k.System, ""
	}
	writeSnapshot(dir, modelsPreparePath, prepare)
	writeSnapshot(dir, modelsEndPath, matchingEnd)
	normalKey, missing := buildKey(dir, "")
	if missing != "" {
		t.Fatalf("matching snapshots reported missing evidence: %s", missing)
	}

	for _, tc := range []struct {
		name, end, captureIssue, want string
	}{
		{name: "relay drop", captureIssue: "GET /v1/models through the run relay failed at the end: connection refused", want: "connection refused"},
		{name: "missing end snapshot", want: "readable end snapshot"},
		{name: "changed model limit", end: strings.Replace(matchingEnd, "262144", "131072", 1), want: "differed between prepare and end"},
		{name: "unusable end response", end: `{"data":[]}`, want: "readable end snapshot"},
		{name: "legacy run", end: matchingEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var prepared map[string]any
			if tc.name != "legacy run" {
				writeSnapshot(dir, modelsPreparePath, prepare)
				var err error
				prepared, err = readModelSnapshot(dir, modelsPreparePath)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.end != "" {
				writeSnapshot(dir, modelsEndPath, tc.end)
			}
			key, missing := buildKey(dir, tc.captureIssue)
			if key != normalKey {
				t.Errorf("system_key = %s, normal run has %s", key, normalKey)
			}
			if (missing == "") != (tc.want == "") || !strings.Contains(missing, tc.want) {
				t.Errorf("missing reason = %q, want %q", missing, tc.want)
			}
			if tc.want != "" {
				issue := tc.captureIssue
				if issue == "" {
					_, issue = readEndModels(dir, prepared)
				}
				if got := endstate.Classify(endstate.Error, []string{issue}, "", nil, 0); got.State != endstate.InfraFail || got.ChargedTo != "infra" {
					t.Errorf("classification = %+v, want infra-fail charged to infra", got)
				}
			}
		})
	}
}

func TestPrepareHighProfile(t *testing.T) {
	const id = "omp-19.2.1_inkling-2-mini_nvfp4_think-high"
	repo := filepath.Join("..", "..")
	sys, err := LoadSystem(repo, id)
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{Repo: repo}
	st := &State{JailRoot: t.TempDir(), Relay: &RunRelay{Port: 18023}}
	if err := r.prepareProfile(st, sys); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{WarmupDirIn, SessionDirIn} {
		if got := strings.Join(AgentArgv(sys, dir, nil), " "); !strings.Contains(got, " --thinking high ") {
			t.Errorf("%s argv does not select high: %s", dir, got)
		}
	}
	profile := st.Jail().ProfileDir()
	models, err := os.ReadFile(filepath.Join(profile, "models.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"          defaultLevel: high\n", "      supportsReasoningEffort: true\n", "    baseUrl: http://127.0.0.1:18023/v1\n"} {
		if !strings.Contains(string(models), "\n"+line) {
			t.Errorf("prepared models.yml is missing %q", strings.TrimSpace(line))
		}
	}
	config, err := os.ReadFile(filepath.Join(profile, "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range schema.Roles {
		if !strings.Contains(string(config), "\n  "+role+": "+sys.ModelArg+"\n") {
			t.Errorf("prepared config.yml does not pin role %s to %s", role, sys.ModelArg)
		}
	}
}
