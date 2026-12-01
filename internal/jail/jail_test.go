package jail

import "testing"

func TestEnvIncludesDefaultGitIdentity(t *testing.T) {
	j := Jail{Root: "/tmp/test-jail"}
	env := j.Env()
	want := map[string]string{
		"GIT_AUTHOR_NAME":     "lmark-agent",
		"GIT_AUTHOR_EMAIL":    "agent@lmark.local",
		"GIT_COMMITTER_NAME":  "lmark-agent",
		"GIT_COMMITTER_EMAIL": "agent@lmark.local",
	}
	for k, v := range want {
		if got := env[k]; got != v {
			t.Fatalf("Env()[%q] = %q, want %q", k, got, v)
		}
	}
}
