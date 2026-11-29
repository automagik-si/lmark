package record

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"automagik.si/lmark/internal/taskmanifest"
)

func fixtureFile(t *testing.T, dir, name, data string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

func TestShadowsBaselinePeriodicAndFinal(t *testing.T) {
	if _, err := exec.LookPath("zstd"); err != nil {
		t.Fatal(err)
	}
	root, work, starter := t.TempDir(), t.TempDir(), t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{work, starter} {
		fixtureFile(t, dir, "build.sh", "#!/bin/sh\n", 0o755)
		if err := os.Symlink("build.sh", filepath.Join(dir, "tool")); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"node_modules/pkg", "src/node_modules/pkg", ".git", ".omp"} {
		fixtureFile(t, work, dir+"/excluded", "sentinel", 0o600)
		if strings.HasPrefix(dir, "src/") {
			if err := os.Mkdir(filepath.Join(starter, "src"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	list, err := taskmanifest.Listing(starter)
	if err != nil {
		t.Fatal(err)
	}
	shadows, err := NewShadows(root, work, filepath.Join(work, "missing"))
	if err != nil {
		t.Fatal(err)
	}
	defer shadows.Abort()
	shadows.Baseline(starter, taskmanifest.TreeSHA256(list))
	delivery := shadows.Delivery(time.Now())
	if shadows.baseline.shot.Miss != "" {
		t.Fatal(shadows.baseline.shot.Miss)
	}

	// Drive the real copy and slot reconciliation with a shifted delivery
	// clock so the test can exercise the cadence without waiting ten minutes.
	shift := 2 * Cadence
	monotonic, err := time.ParseDuration(shadows.bounds.Delivery.MonoNS + "ns")
	if err != nil {
		t.Fatal(err)
	}
	shadows.bounds.Delivery.UTC = delivery.Add(-shift)
	shadows.bounds.Delivery.MonoNS = strconv.FormatInt((monotonic - shift).Nanoseconds(), 10)
	shadows.baseline.shot.Scheduled = shadows.bounds.Delivery.UTC
	shadows.bounds.T0 = shadows.bounds.Delivery.UTC
	offset := int64(0)
	shadows.bounds.DeliveryToT0NS = &offset
	fixtureFile(t, work, "untracked.lock", "periodic", 0o600)
	slot := shadows.bounds.T0.Add(Cadence)
	shadows.periodic = append(shadows.periodic, captureView(root, work, "1", slot, time.Time{}))
	fixtureFile(t, work, "untracked.lock", "final", 0o600)
	end, clock := SampleClock()
	bounds, err := shadows.Finish(end, clock, true)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := StartProducer(root, "relay", delivery)
	if err != nil {
		t.Fatal(err)
	}
	if err := relay.Close(end, 0); err != nil {
		t.Fatal(err)
	}
	capture, err := Finalize(root, "test/null/1", bounds, delivery.Add(-shift))
	if err != nil {
		t.Fatal(err)
	}
	if !capture.Summary.Coverage.Traffic || capture.Summary.SnapshotAttempts != 4 || capture.Summary.SnapshotMisses != 1 {
		t.Fatalf("unexpected coverage %+v", capture.Summary)
	}
	chain, err := os.ReadFile(filepath.Join(root, Chain))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadChain(bytes.NewReader(chain), "test/null/1"); err != nil {
		t.Fatal(err)
	}
	for line := range bytes.SplitSeq(bytes.TrimSpace(chain), []byte("\n")) {
		var e entry
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		if e.Kind != "snapshot" {
			continue
		}
		var s Snapshot
		if err := json.Unmarshal(e.Payload, &s); err != nil {
			t.Fatal(err)
		}
		if s.Slot == "2" {
			if s.Archive != nil || s.Miss == "" {
				t.Fatal("elapsed slot must be an explicit miss")
			}
			continue
		}
		if s.Archive == nil {
			t.Fatalf("%s: %s", s.Slot, s.Miss)
		}
		archive, err := exec.Command("zstd", "-d", "-q", "-c", filepath.Join(root, s.Archive.Path)).Output()
		if err != nil {
			t.Fatal(err)
		}
		tarReader := tar.NewReader(bytes.NewReader(archive))
		contents := map[string]string{}
		for {
			h, err := tarReader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if excluded(filepath.Base(strings.TrimRight(h.Name, "/"))) || strings.Contains(h.Name, "excluded") {
				t.Fatalf("unexpected archived path %s", h.Name)
			}
			if h.Name == "build.sh" && h.Mode&0o100 == 0 {
				t.Fatal("executable bit lost")
			}
			if h.Name == "tool" && h.Linkname != "build.sh" {
				t.Fatal("relative link lost")
			}
			data, err := io.ReadAll(tarReader)
			if err != nil {
				t.Fatal(err)
			}
			contents[h.Name] = string(data)
		}
		want := map[string]string{"baseline": "", "1": "periodic", "final": "final"}[s.Slot]
		if contents["untracked.lock"] != want {
			t.Fatalf("%s did not contain expected snapshot content", s.Slot)
		}
	}
}

func TestSnapshotRejectsBoundaryAndEscapingLink(t *testing.T) {
	root, work := t.TempDir(), t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, work, "new", "after end", 0o600)
	if shot := captureView(root, work, "final", time.Now(), time.Now().Add(-time.Hour)); shot.shot.Miss != "workspace change time is later than t_end" || shot.path != "" {
		t.Fatalf("post-boundary state was retained: %#v", shot.shot)
	}
	if err := os.Symlink("../outside", filepath.Join(work, "bad")); err != nil {
		t.Fatal(err)
	}
	if shot := captureView(root, work, "1", time.Now(), time.Time{}); shot.shot.Miss != "workspace link escapes the archived tree" || shot.path != "" {
		t.Fatalf("escaping link was retained: %#v", shot.shot)
	}
}

func TestManifestRejectsDuplicateAndConfusingPaths(t *testing.T) {
	for _, f := range []string{"../escape", "a/../alias", "/absolute", "a//b", "\\separator", sealFile, signature} {
		raw := []byte(fmt.Sprintf(`{"run":"test/null/1","files":[{"path":%q,"sha256":%q,"bytes":0}]}`, f, zeroDigest))
		if _, err := parseManifest(raw, "test/null/1"); err == nil {
			t.Fatalf("accepted %s", f)
		}
	}
	raw := []byte(fmt.Sprintf(`{"run":"test/null/1","files":[{"path":"a","sha256":%q,"bytes":0},{"path":"a","sha256":%q,"bytes":0}]}`, zeroDigest, zeroDigest))
	if _, err := parseManifest(raw, "test/null/1"); err == nil {
		t.Fatal("accepted duplicate path")
	}
}
