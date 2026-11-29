package scrub

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeVerifier(t *testing.T, output any, status int) string {
	t.Helper()
	return verifierScript(t, fmt.Sprintf("cat <<'RESULT'\n%s\nRESULT\nexit %d\n", mustJSON(t, output), status))
}

func verifierScript(t *testing.T, body string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "lmark")
	script := "#!/bin/sh\n[ \"$#\" = 4 ] && [ \"$1\" = verify ] && [ \"$2\" = --verifier-root ] && [ \"$4\" = viewer/null/1 ] || exit 99\n" + body
	if err := os.WriteFile(name, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestOfflineVerifyContract(t *testing.T) {
	pin := digest([]byte("synthetic verification"))
	ok := verification{
		Run: "viewer/null/1", Sandbox: "jailed, unofficial", Reasons: []string{}, SealSHA256: pin, Revision: pin,
	}
	ctx := context.Background()
	for _, tt := range []struct {
		name   string
		v      verification
		status int
		valid  bool
	}{
		{"verified", ok, 0, true},
		{"unexpected-exit", ok, 3, false},
		{"wrong-run", verification{Run: "viewer/null/2", Reasons: []string{}, SealSHA256: pin, Revision: pin}, 0, false},
		{"reasons", verification{Run: ok.Run, Reasons: []string{"synthetic failure"}, SealSHA256: pin, Revision: pin}, 0, false},
		{"missing-reasons", verification{Run: ok.Run, SealSHA256: pin, Revision: pin}, 0, false},
		{"invalid-revision", verification{Run: ok.Run, Reasons: []string{}, SealSHA256: pin, Revision: "sha256:xyz"}, 0, false},
		{"invalid-seal", verification{Run: ok.Run, Reasons: []string{}, Revision: pin}, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runOfflineVerify(ctx, fakeVerifier(t, tt.v, tt.status), "/control/verifier", ok.Run)
			if (err == nil) != tt.valid {
				t.Fatalf("offline verification success = %v, want %v", err == nil, tt.valid)
			}
		})
	}
	for _, tt := range []struct{ name, tool string }{
		{"absent", "/missing/synthetic/lmark"},
		{"malformed-output", verifierScript(t, "printf 'not a record'\n")},
		{"extra-output", verifierScript(t, fmt.Sprintf("printf '%%s\\n' '%s' 'unrelated'\n", mustJSON(t, ok)))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := runOfflineVerify(ctx, tt.tool, "/control/verifier", ok.Run); err == nil {
				t.Fatal("unexpected verification success")
			}
		})
	}
	t.Run("deadline", func(t *testing.T) {
		binary := verifierScript(t, "exec /bin/sleep 60\n")
		ctx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel()
		if _, err := runOfflineVerify(ctx, binary, "/control/verifier", ok.Run); err == nil {
			t.Fatal("timed out offline verifier was accepted")
		}
	})
}

func TestReceiptUsesVerifiedFrozenRevision(t *testing.T) {
	o := fixtureOptions(t, "bubblewrap", nil)
	rel := "record-v1/" + o.RunID + "/sealed"
	if err := o.Verifier.MkdirAll(rel, 0o700); err != nil {
		t.Fatal(err)
	}
	frozen := filepath.Join(o.Verifier.Path, filepath.FromSlash(rel))
	hashes := make(map[string]string)
	for _, file := range []string{"measurements.json", "manifest.json"} {
		b, err := os.ReadFile(filepath.Join(o.RunDir, file))
		if err != nil || os.WriteFile(filepath.Join(frozen, file), b, 0o600) != nil {
			t.Fatal("could not make frozen synthetic source")
		}
		hashes[file] = strings.TrimPrefix(digest(b), "sha256:")
	}
	raw := writeFixtureJSON(t, frozen, "seal.json", map[string]string{
		"version": "record/1", "run": o.RunID, "sandbox": "jailed, unofficial",
		"measurements_sha256": hashes["measurements.json"], "manifest_sha256": hashes["manifest.json"],
	})
	v := verification{Run: o.RunID, Sandbox: "jailed, unofficial", Reasons: []string{},
		SealSHA256: digest(raw), Revision: digest([]byte("synthetic stable revision"))}
	o.Verify = OfflineVerifier(fakeVerifier(t, v, 0), o.Verifier, o.RunID)
	// The live source is no longer a valid record. The signed revision
	// remains the only basis of derivation.
	if err := os.WriteFile(filepath.Join(o.RunDir, "measurements.json"), []byte("changed live source"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, pin, err := Stage(context.Background(), o)
	if err != nil || r.Exit != 0 || r.Revision != v.Revision || r.Seal != v.SealSHA256 {
		t.Fatalf("did not derive from a verified frozen revision: %+v", r)
	}
	v.Revision = digest([]byte("different stable revision"))
	o.Verify = OfflineVerifier(fakeVerifier(t, v, 0), o.Verifier, o.RunID)
	if code, _ := Check(context.Background(), o, pin, false); code != 2 {
		t.Fatalf("changed verified revision returned %d", code)
	}
}
