package scrub

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"automagik.si/lmark/internal/probe"
)

const fictionalName = "Juniper Vale"

func TestPinnedMediaControls(t *testing.T) {
	provisioned := os.Getenv("LMARK_TEST_MEDIA_ROOT")
	if provisioned == "" {
		t.Skip("set LMARK_TEST_MEDIA_ROOT to the provisioned verifier for real OCR controls")
	}
	ctx := context.Background()
	root, err := os.OpenRoot(provisioned)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	manifest, err := root.ReadFile(mediaToolDir + "/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifestPin := digest(manifest)
	tools, err := loadMediaTools(ctx, root, provisioned, manifestPin)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := t.TempDir()
	still := controlStill(t, tools, fixtures, "note.png", fictionalName, 32, "000000")
	blank := controlStill(t, tools, fixtures, "blank.png", "", 32, "000000")
	frames := [][]byte{blank, still, blank}
	clip := controlVideo(t, tools, t.TempDir(), frames, "0", nil)
	tagged := controlVideo(t, tools, t.TempDir(), [][]byte{blank}, "18", []string{"-metadata", "comment=" + fictionalName})
	audio := controlVideo(t, tools, t.TempDir(), frames, "18", []string{"-f", "lavfi", "-i", "anullsrc", "-shortest"})
	pngTag := controlPNGChunk(blank, "tEXt", []byte("Comment\x00"+fictionalName))
	broken := corruptPNG(blank)
	if bytes.Contains(still, []byte(fictionalName)) || bytes.Contains(clip, []byte(fictionalName)) {
		t.Fatal("pixel-only controls contain the seed as raw bytes")
	}
	base := fixtureOptions(t, "bubblewrap", nil)
	copyControlTools(t, provisioned, base.Verifier.Path)

	testCases := []struct {
		name, ext  string
		data       []byte
		pts        []int64
		code       int
		rule       string
		at         string
		distinct   int
		reviewTest bool
	}{
		{"still-pixel-only", "png", still, []int64{0}, 1, "local-identity", "/frame:1/ocr", 1, false},
		{"clip-frame-two", "mp4", clip, []int64{0, 1000, 2000}, 1, "local-identity", "/frame:2/ocr", 2, false},
		{"png-metadata", "png", pngTag, []int64{0}, 1, "local-identity", "/chunk:", 1, false},
		{"mp4-metadata", "mp4", tagged, []int64{0}, 1, "local-identity", "/box:", 1, false},
		{"pending-review", "png", blank, []int64{0}, 1, "frame-review", "", 1, true},
		{"timestamp-mismatch", "mp4", clip, []int64{0, 999, 2000}, 2, "media-decode", "", 0, false},
		{"missing-frame", "mp4", clip, []int64{0, 1000}, 2, "media-decode", "", 0, false},
		{"decoder-error", "png", broken, []int64{0}, 2, "media-decode", "", 0, false},
		{"extra-audio-stream", "mp4", audio, []int64{0, 1000, 2000}, 2, "media-decode", "", 0, false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			o := controlCandidate(t, base, tc.name, tc.ext, tc.data, manifestPin, tc.pts)
			report, pin, err := Stage(ctx, o)
			if err != nil || report.Exit != tc.code || !findingAt(report, tc.rule, tc.at) {
				t.Fatalf("got exit %d, want %d at %s, findings %+v, error %v", report.Exit, tc.code, tc.at, report.Findings, err)
			}
			t.Logf("exit=%d report=%s", report.Exit, pin)
			if tc.distinct > 0 {
				if len(report.MediaScans) != 1 {
					t.Fatal("media scan receipt missing")
				}
				var got mediaScan
				scan := report.MediaScans[0]
				if err := readObject(o.Verifier.Root, mediaScanGroup, scan.Scan, &got, true); err != nil ||
					len(got.Distinct) != tc.distinct || len(got.Frames) != len(tc.pts) {
					t.Fatalf("incorrect frame receipt: %+v, error %v", got, err)
				}
				t.Logf("decode_frames=%d distinct=%d scan=%s review=%s", len(got.Frames), len(got.Distinct), scan.Scan, scan.Review)
				if tc.reviewTest {
					testFrameDecisions(t, o, got, scan)
				}
			}
		})
	}
	t.Run("missing-and-changed-tools", func(t *testing.T) {
		const rel = mediaToolDir + "/env/bin/tesseract"
		if err := base.Verifier.Rename(rel, "aside-tesseract"); err != nil {
			t.Fatal(err)
		}
		o := controlCandidate(t, base, "no-ocr", "png", blank, manifestPin, []int64{0})
		r, _, err := Stage(ctx, o)
		if err != nil || r.Exit != 2 || !hasRule(r, "media-tools") {
			t.Fatalf("missing OCR did not return scan error: %+v, %v", r.Findings, err)
		}
		if err := base.Verifier.WriteFile(rel, []byte("synthetic changed pin"), 0o700); err != nil {
			t.Fatal(err)
		}
		o = controlCandidate(t, base, "changed-ocr", "png", blank, manifestPin, []int64{0})
		r, _, err = Stage(ctx, o)
		if err != nil || r.Exit != 2 || !hasRule(r, "media-tools") {
			t.Fatalf("changed OCR did not return scan error: %+v, %v", r.Findings, err)
		}
		t.Log("missing OCR exit=2; changed OCR exit=2")
	})
	t.Run("small-low-contrast", func(t *testing.T) {
		measureLabelControls(t, tools)
	})
	archive := os.Getenv("LMARK_TEST_MEDIA_ARCHIVE")
	if archive != "" {
		for _, group := range []string{"media", "scrub/reports"} {
			source, err := fs.Sub(base.Verifier.FS(), group)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(filepath.Join(archive, group), source); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func findingAt(r *Report, rule, location string) bool {
	for _, finding := range r.Findings {
		if finding.Rule == rule && strings.Contains(finding.Location, location) {
			return true
		}
	}
	return false
}

func copyControlTools(t *testing.T, from, to string) {
	t.Helper()
	src, dst := filepath.Join(from, mediaToolDir), filepath.Join(to, mediaToolDir)
	if err := os.MkdirAll(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	// Copy manifest and clone only the immutable files the verifier executes.
	for _, start := range []string{"env", "manifest.json"} {
		err := filepath.WalkDir(filepath.Join(src, start), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			out := filepath.Join(dst, rel)
			if d.IsDir() {
				return os.Mkdir(out, 0o700)
			}
			if d.Type() == os.ModeSymlink {
				link, err := os.Readlink(p)
				if err != nil {
					return err
				}
				return os.Symlink(link, out)
			}
			return os.Link(p, out)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func controlCandidate(t *testing.T, base Options, name, ext string, b []byte, tools string, pts []int64) Options {
	t.Helper()
	o := base
	dir := t.TempDir()
	stage, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stage.Close() })
	o.Stage = &probe.Store{Root: stage, Path: dir}
	o.Dictionary.Identity = []string{fictionalName}
	item := Input{Path: "capture." + ext, Source: name + "." + ext, SHA256: digest(b), Kind: "media"}
	if err := probe.Write(o.Verifier.Root, "scrub/inputs/"+item.Source, b, true); err != nil {
		t.Fatal(err)
	}
	idx := mediaIndex{Version: "media-index/1", Artifact: item.SHA256, Width: 640, Height: 360, PTS: pts}
	if ext == "mp4" {
		idx.TimeBase = "1/24000"
	}
	item.MediaIndex = put(t, o.Verifier, mediaIndexGroup, idx)
	o.Plan = Plan{
		Version: "scrub-plan/1", Inputs: []Input{item}, Target: "private-control",
		BrandSubset: digest([]byte("synthetic public fixture")), MediaTools: tools,
	}
	o.Plan.Clearance = put(t, o.Verifier, "scrub/clearance", clearanceEvidence{
		Version: "brand-clearance/1", Target: o.Plan.Target, Subset: o.Plan.BrandSubset,
		Source: map[string]string{item.Source: item.SHA256},
	})
	return o
}

func controlStill(t *testing.T, tools *mediaTools, dir, name, text string, size int, color string) []byte {
	t.Helper()
	out := filepath.Join(dir, name)
	args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c=white:s=640x360"}
	if text != "" {
		font := filepath.Join(tools.dir, "env/fonts/DejaVuSans.ttf")
		args = append(args, "-vf", fmt.Sprintf("drawtext=fontfile=%s:text=%s:fontsize=%d:fontcolor=0x%s:x=30:y=60", font, text, size, color))
	}
	args = append(args, "-frames:v", "1", "-threads", "1", "-pix_fmt", "rgb24", "-update", "1", out)
	runControlFFmpeg(t, tools, args)
	return readControl(t, out)
}

func controlVideo(t *testing.T, tools *mediaTools, dir string, frames [][]byte, crf string, extra []string) []byte {
	t.Helper()
	for n, data := range frames {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("frame-%d.png", n)), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-nostdin", "-v", "error", "-framerate", "24", "-i", filepath.Join(dir, "frame-%d.png")}
	args = append(args, extra...)
	out := filepath.Join(dir, "control.mp4")
	args = append(args, "-c:v", "libx264", "-crf", crf, "-threads", "1", "-pix_fmt", "yuv420p",
		"-video_track_timescale", "24000", "-movflags", "+faststart", out)
	runControlFFmpeg(t, tools, args)
	return readControl(t, out)
}

func runControlFFmpeg(t *testing.T, tools *mediaTools, args []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := tools.command(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("control generation failed: %v\n%s", err, out)
	}
}

func readControl(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func controlPNGChunk(png []byte, kind string, payload []byte) []byte {
	index := len(png) - 12
	b := bytes.Clone(png[:index])
	b = binary.BigEndian.AppendUint32(b, uint32(len(payload)))
	b = append(b, kind...)
	b = append(b, payload...)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[index+4:]))
	return append(b, png[index:]...)
}

func corruptPNG(png []byte) []byte {
	b := bytes.Clone(png)
	for offset := 8; offset < len(b)-12; {
		size := int(binary.BigEndian.Uint32(b[offset:]))
		if string(b[offset+4:offset+8]) == "IDAT" {
			b[offset+8] = 0
			binary.BigEndian.PutUint32(b[offset+8+size:], crc32.ChecksumIEEE(b[offset+4:offset+8+size]))
			return b
		}
		offset += size + 12
	}
	panic("synthetic PNG has no IDAT")
}

func testFrameDecisions(t *testing.T, o Options, scan mediaScan, receipt MediaEvidence) {
	t.Helper()
	ctx := context.Background()
	review := mediaReview{Version: "media-review/1", Scan: receipt.Scan, Reviewer: "Fictional control reviewer", Decisions: map[string]string{}}
	frame := scan.Frames[0].Pixel
	for _, decision := range []string{"pending", "rejected", "unreadable", "unresolved", "approved"} {
		review.Decisions[frame] = decision
		pin := put(t, o.Verifier, mediaReviewGroup, review)
		approved, err := checkFrameReview(o.Verifier.Root, pin, receipt.Scan, scan)
		if err != nil || approved != (decision == "approved") {
			t.Fatalf("unexpected review outcome for %q: %v, %v", decision, approved, err)
		}
	}
	o.Plan.Inputs[0].MediaReview = put(t, o.Verifier, mediaReviewGroup, review)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	o.Stage = &probe.Store{Root: root, Path: dir}
	r, pin, err := Stage(ctx, o)
	if err != nil || r.Exit != 0 {
		t.Fatalf("approved synthetic still did not pass: %+v, %v", r.Findings, err)
	}
	if code, err := Check(ctx, o, pin, false); code != 0 || err != nil {
		t.Fatalf("approved synthetic still handoff = %d, %v", code, err)
	}
	if code, _ := Check(ctx, o, pin, true); code != 1 {
		t.Fatalf("jailed synthetic still release check = %d, want 1", code)
	}
	frameObject := mediaFrameGroup + "/" + strings.TrimPrefix(scan.Distinct[frame].Image, "sha256:")
	aside := "aside-frame"
	if err := o.Verifier.Rename(frameObject, aside); err != nil {
		t.Fatal(err)
	}
	if code, _ := Check(ctx, o, pin, false); code != 2 {
		t.Fatalf("missing review image handoff = %d, want 2", code)
	}
	if err := o.Verifier.Rename(aside, frameObject); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(o.Plan.Inputs[0].Path, []byte("changed staged file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := Check(ctx, o, pin, false); code != 2 {
		t.Fatalf("changed media handoff = %d, want 2", code)
	}
	t.Log("approved synthetic still exit=0; handoff exit=0; jailed release exit=1; missing frame receipt or changed bytes exit=2")
}

func measureLabelControls(t *testing.T, tools *mediaTools) {
	t.Helper()
	dir := t.TempDir()
	for _, size := range []int{32, 18, 12, 9, 7, 6} {
		for _, color := range []string{"000000", "d0d0d0", "f7f7f7", "fdfdfd"} {
			name := fmt.Sprintf("label-%d-%s.png", size, color)
			still := controlStill(t, tools, dir, name, fictionalName, size, color)
			clip := controlVideo(t, tools, t.TempDir(), [][]byte{still}, "18", nil)
			clipPath := filepath.Join(dir, strings.TrimSuffix(name, ".png")+".mp4")
			if err := os.WriteFile(clipPath, clip, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, input := range []struct{ path, demuxer, clock string }{
				{filepath.Join(dir, name), "png_pipe", ""},
				{clipPath, "mov", "1/24000"},
			} {
				var recognized bool
				start := time.Now()
				index := mediaIndex{Width: 640, Height: 360, PTS: []int64{0}, TimeBase: input.clock}
				err := tools.decode(context.Background(), input.path, input.demuxer, index, func(_ int, pixels []byte) error {
					var p bytes.Buffer
					frame := image.NRGBA{Pix: pixels, Stride: index.Width * 4, Rect: image.Rect(0, 0, index.Width, index.Height)}
					encoder := png.Encoder{CompressionLevel: png.BestSpeed}
					if err := encoder.Encode(&p, &frame); err != nil {
						return err
					}
					b, err := tools.ocr(context.Background(), p.Bytes())
					recognized = strings.Contains(strings.ToLower(string(b)), strings.ToLower(fictionalName))
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				if size == 32 && color == "000000" && !recognized {
					t.Fatal("strong positive label did not calibrate")
				}
				t.Logf("size_px=%d foreground=#%s format=%s recognized=%t elapsed_ms=%d",
					size, color, filepath.Ext(input.path), recognized, time.Since(start).Milliseconds())
			}
		}
	}
}
