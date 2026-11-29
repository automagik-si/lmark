package scrub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/jcs"
)

const (
	mediaIndexGroup  = "media/indexes"
	mediaScanGroup   = "media/scans"
	mediaReviewGroup = "media/reviews"
	mediaFrameGroup  = "media/frames"
	maxFrames        = 5000
	maxPixels        = 16 << 20
)

type mediaIndex struct {
	Version  string  `json:"version"`
	Artifact string  `json:"artifact_sha256"`
	Seal     string  `json:"seal_sha256,omitempty"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	TimeBase string  `json:"time_base,omitempty"`
	PTS      []int64 `json:"pts"`
}

type scannedFrame struct {
	Pixel string `json:"pixel_sha256"`
	PTS   int64  `json:"pts"`
}

type frameEvidence struct {
	Image string `json:"image_sha256"`
	OCR   string `json:"ocr_sha256"`
}

type mediaScan struct {
	Version  string                   `json:"version"`
	Artifact string                   `json:"artifact_sha256"`
	Index    string                   `json:"index_sha256"`
	Tools    string                   `json:"tools_sha256"`
	Complete bool                     `json:"decode_complete"`
	Frames   []scannedFrame           `json:"frames"`
	Distinct map[string]frameEvidence `json:"distinct"`
}

type mediaReview struct {
	Version   string            `json:"version"`
	Scan      string            `json:"scan_sha256"`
	Reviewer  string            `json:"reviewer,omitempty"`
	Decisions map[string]string `json:"decisions"`
}

type MediaEvidence struct {
	Artifact string `json:"artifact_sha256"`
	Scan     string `json:"scan_sha256"`
	Review   string `json:"review_sha256,omitempty"`
}

type inspectedFrame struct {
	frameEvidence
	text []byte
}

func stagedMediaFormat(name string, data []byte) string {
	ext := strings.ToLower(path.Ext(name))
	if ext == ".png" && bytes.HasPrefix(data, pngMagic) ||
		ext == ".mp4" && len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return ext
	}
	return ""
}

func (c *candidate) inspectMedia(ctx context.Context, item Input, data []byte, format, where string) {
	a := c.audit(item.SHA256)
	if c.opts.Plan.WithholdMedia != "" {
		a.finding(matchRule{clearance, "withheld-media-present", "withheld media is present in the candidate"}, where)
	}
	if format != ".png" && format != ".mp4" {
		a.gap("media-format", where, "media is outside the supported still and silent video profiles")
		return
	}
	var index mediaIndex
	root := c.opts.Verifier.Root
	if err := readMediaObject(root, mediaIndexGroup, item.MediaIndex, &index); err != nil ||
		!index.valid(item.SHA256, c.report.Seal, format) {
		a.gap("media-index", where, "capture index is missing or does not cover the candidate bytes")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	tools, err := loadMediaTools(ctx, root, c.opts.Verifier.Path, c.opts.Plan.MediaTools)
	if err != nil {
		a.gap("media-tools", where, "pinned media tools are unavailable or have changed")
		return
	}
	scan := mediaScan{
		Version: "media-scan/1", Artifact: item.SHA256, Index: item.MediaIndex,
		Tools: c.opts.Plan.MediaTools, Frames: []scannedFrame{}, Distinct: map[string]frameEvidence{},
	}
	if err := c.decodeMedia(ctx, tools, data, format, index, a, where, &scan); err != nil {
		a.gap("media-decode", where, err.Error())
	} else if err := tools.verify(ctx, root); err != nil {
		a.gap("media-tools", where, "media tools changed during inspection")
	} else {
		scan.Complete = true
	}
	pin, err := c.opts.Verifier.Put(mediaScanGroup, scan)
	if err != nil {
		a.gap("media-receipt", where, "private frame scan receipt could not be saved")
		return
	}
	if !scan.Complete {
		c.report.MediaScans = append(c.report.MediaScans, MediaEvidence{Artifact: item.SHA256, Scan: pin})
		return
	}
	reviewPin, approved, err := c.review(item.MediaReview, pin, scan)
	c.report.MediaScans = append(c.report.MediaScans, MediaEvidence{item.SHA256, pin, reviewPin})
	if err != nil {
		a.gap("media-review", where, "the private review ledger is missing, invalid or changed")
		return
	}
	if !approved {
		a.finding(matchRule{clearance, "frame-review", "at least one frame lacks a clear decision for text, identity and brand"}, where)
	}
}

// Require canonical private objects so duplicate keys cannot silently replace
// an index field or an earlier decision for the same pixel digest.
func readMediaObject(root *os.Root, group, pin string, value any) error {
	if err := readObject(root, group, pin, value, true); err != nil {
		return err
	}
	canonical, err := jcs.SHA256Key(value)
	if err != nil || canonical != pin {
		return errors.New("media object is not in canonical form")
	}
	return nil
}

func (c *candidate) checkMediaHandoff(ctx context.Context, report Report, entries []Entry) error {
	missing := errors.New("media receipts are incomplete or changed")
	specs := make(map[string]Input)
	for _, input := range c.opts.Plan.Inputs {
		if input.Kind == "media" {
			specs[input.Path] = input
		}
	}
	if len(specs) == 0 {
		if len(report.MediaScans) != 0 || report.Media == "cleared" {
			return missing
		}
		return nil
	}
	if report.Media != "cleared" || c.opts.Plan.WithholdMedia != "" || len(report.MediaScans) != len(specs) {
		return missing
	}
	n := 0
	root := c.opts.Verifier.Root
	for _, entry := range entries {
		spec, media := specs[entry.Path]
		if !media {
			continue
		}
		binding := report.MediaScans[n]
		n++
		var scan mediaScan
		var index mediaIndex
		if binding.Artifact != entry.Digest || binding.Review != spec.MediaReview ||
			readMediaObject(root, mediaScanGroup, binding.Scan, &scan) != nil ||
			scan.Version != "media-scan/1" || !scan.Complete || scan.Artifact != entry.Digest ||
			scan.Tools != c.opts.Plan.MediaTools || scan.Index != spec.MediaIndex ||
			readMediaObject(root, mediaIndexGroup, scan.Index, &index) != nil ||
			!index.valid(entry.Digest, report.Seal, strings.ToLower(path.Ext(entry.Path))) ||
			len(scan.Frames) != len(index.PTS) {
			return missing
		}
		got := make(map[string]bool)
		for i, frame := range scan.Frames {
			if frame.PTS != index.PTS[i] || !digestRE.MatchString(frame.Pixel) {
				return missing
			}
			got[frame.Pixel] = true
		}
		if len(got) != len(scan.Distinct) {
			return missing
		}
		for key := range got {
			frame := scan.Distinct[key]
			if ctx.Err() != nil || !digestRE.MatchString(frame.OCR) || !digestRE.MatchString(frame.Image) {
				return missing
			}
			name := mediaFrameGroup + "/" + strings.TrimPrefix(frame.Image, "sha256:")
			b, err := readFile(root, name, maxFile)
			if err != nil || digest(b) != frame.Image {
				return missing
			}
		}
		if approved, err := checkFrameReview(root, binding.Review, binding.Scan, scan); err != nil || !approved {
			return missing
		}
	}
	if n != len(specs) {
		return missing
	}
	return nil
}

var mediaTimeBase = regexp.MustCompile(`^[1-9][0-9]{0,8}/[1-9][0-9]{0,8}$`)

func (i mediaIndex) valid(artifact, seal, format string) bool {
	if i.Version != "media-index/1" || i.Artifact != artifact || i.Seal != seal ||
		i.Width <= 0 || i.Height <= 0 || i.Width > 8192 || i.Height > 8192 || i.Width*i.Height > maxPixels ||
		len(i.PTS) == 0 || len(i.PTS) > maxFrames {
		return false
	}
	if format == ".png" {
		return i.TimeBase == "" && slices.Equal(i.PTS, []int64{0})
	}
	if !mediaTimeBase.MatchString(i.TimeBase) {
		return false
	}
	for n, pts := range i.PTS {
		if pts < -(1<<53)+1 || pts > (1<<53)-1 || n > 0 && pts <= i.PTS[n-1] {
			return false
		}
	}
	return true
}

func (c *candidate) review(reviewPin, scanPin string, scan mediaScan) (string, bool, error) {
	if reviewPin == "" {
		review := mediaReview{Version: "media-review/1", Scan: scanPin, Decisions: map[string]string{}}
		for frame := range scan.Distinct {
			review.Decisions[frame] = "pending"
		}
		pin, err := c.opts.Verifier.Put(mediaReviewGroup, review)
		return pin, false, err
	}
	approved, err := checkFrameReview(c.opts.Verifier.Root, reviewPin, scanPin, scan)
	return reviewPin, approved, err
}

func checkFrameReview(root *os.Root, reviewPin, scanPin string, scan mediaScan) (bool, error) {
	var review mediaReview
	if err := readMediaObject(root, mediaReviewGroup, reviewPin, &review); err != nil ||
		review.Version != "media-review/1" || review.Scan != scanPin || len(review.Decisions) != len(scan.Distinct) {
		return false, errors.New("invalid or incomplete frame review ledger")
	}
	reviewer := strings.TrimSpace(review.Reviewer) != ""
	approved := reviewer
	for frame := range scan.Distinct {
		switch review.Decisions[frame] {
		case "approved":
			if !reviewer {
				return false, errors.New("approved decision without a reviewer")
			}
		case "pending", "rejected", "unreadable", "unresolved":
			approved = false
		default:
			return false, errors.New("missing or invalid frame decision")
		}
	}
	return approved, nil
}

func (c *candidate) decodeMedia(ctx context.Context, tools *mediaTools, data []byte, format string, idx mediaIndex, a audit, where string, scan *mediaScan) error {
	verifier := c.opts.Verifier
	if err := verifier.Root.MkdirAll("media", 0o700); err != nil {
		return errors.New("private media directory is unavailable")
	}
	info, err := verifier.Root.Lstat("media")
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("private media directory is unsafe")
	}
	file, err := os.CreateTemp(filepath.Join(verifier.Path, "media"), ".decode-")
	if err != nil {
		return errors.New("private decoder input could not be staged")
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if errors.Join(err, file.Close()) != nil {
		return errors.New("private decoder input could not be staged")
	}

	demuxer := "png_pipe"
	if format == ".png" {
		if err := strictPNG(data); err != nil {
			return err
		}
	} else {
		demuxer = "mov"
		layout, err := a.mp4(data, where)
		if err != nil {
			return err
		}
		if err := tools.probeVideo(ctx, file.Name(), data, idx, layout, a, where); err != nil {
			return err
		}
	}
	return tools.decode(ctx, file.Name(), demuxer, idx, func(n int, pixels []byte) error {
		frame := image.NRGBA{Pix: pixels, Stride: idx.Width * 4, Rect: image.Rect(0, 0, idx.Width, idx.Height)}
		if format == ".png" && !frame.Opaque() {
			return errors.New("transparent still requires additional inspection")
		}
		return c.inspectFrame(ctx, tools, a, where, idx.PTS[n], n, &frame, scan)
	})
}

func (c *candidate) inspectFrame(ctx context.Context, tools *mediaTools, a audit, where string, pts int64, n int, frame *image.NRGBA, scan *mediaScan) error {
	// A fixed-width geometry prefix prevents equal byte sequences with
	// different row boundaries from sharing an inspection.
	hash := sha256.New()
	fmt.Fprintf(hash, "%08x%08x", frame.Rect.Dx(), frame.Rect.Dy())
	hash.Write(frame.Pix)
	pixel := "sha256:" + hex.EncodeToString(hash.Sum(nil))
	cached, ok := c.frames[pixel]
	if !ok {
		var b bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&b, frame); err != nil {
			return errors.New("native frame could not be preserved")
		}
		text, err := tools.ocr(ctx, b.Bytes())
		if err != nil {
			return err
		}
		if len(text) > a.remaining {
			return errors.New("OCR text exceeds the remaining scanner budget")
		}
		receipt, err := c.opts.Verifier.PutBytes(mediaFrameGroup, b.Bytes())
		if err != nil {
			return errors.New("private review image could not be saved")
		}
		cached = inspectedFrame{frameEvidence{Image: receipt, OCR: digest(text)}, text}
		c.frames[pixel] = cached
	}
	if _, seen := scan.Distinct[pixel]; !seen {
		a.text(cached.text, fmt.Sprintf("%s/frame:%d/ocr", where, n+1), 0)
		scan.Distinct[pixel] = cached.frameEvidence
	}
	scan.Frames = append(scan.Frames, scannedFrame{pixel, pts})
	return nil
}

type cappedOutput struct {
	buf   bytes.Buffer
	limit int
}

func (out *cappedOutput) Write(b []byte) (int, error) {
	if len(b) > out.limit-out.buf.Len() {
		return 0, errors.New("media process output limit reached")
	}
	return out.buf.Write(b)
}

func (t *mediaTools) ocr(ctx context.Context, pngBytes []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out := cappedOutput{limit: 1 << 16}
	cmd := t.command(ctx, "tesseract", "stdin", "stdout", "--tessdata-dir",
		filepath.Join(t.dir, t.manifest.Tessdata), "-l", "eng", "--psm", "11", "--dpi", "144")
	cmd.Stdin = bytes.NewReader(pngBytes)
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, errors.New("OCR failed or exceeded its output or time limit")
	}
	return out.buf.Bytes(), nil
}

var (
	decodeFrame = regexp.MustCompile(`(?m)^\[Parsed_showinfo[^\n]+?\]\s+n:\s*([0-9]+)\s+pts:\s*(-?[0-9]+)[^\n]+?\bs:([0-9]+)x([0-9]+)\s`)
	decodeClock = regexp.MustCompile(`(?m)^\[Parsed_showinfo[^\n]+?\]\s+config in time_base: ([0-9]+/[0-9]+),`)
)

func (t *mediaTools) decode(ctx context.Context, in, demuxer string, idx mediaIndex, frame func(int, []byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stderr := cappedOutput{limit: 16 << 20}
	cmd := t.command(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "info",
		"-xerror", "-max_alloc", "268435456", "-copyts", "-filter_threads", "1",
		"-threads", "1", "-err_detect", "explode", "-protocol_whitelist", "file,pipe",
		"-noautorotate", "-f", demuxer, "-i", in, "-map", "0:v:0", "-fps_mode",
		"passthrough", "-vf", "format=rgba,showinfo=checksum=0", "-c:v", "rawvideo",
		"-threads", "1", "-f", "rawvideo", "pipe:1")
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return errors.New("pinned decoder could not start")
	}

	pixels := make([]byte, idx.Width*idx.Height*4)
	var scanErr error
	for n := range idx.PTS {
		if _, err := io.ReadFull(stdout, pixels); err != nil {
			scanErr = errors.New("decoder returned fewer pixels or frames than indexed")
			break
		}
		if scanErr = frame(n, pixels); scanErr != nil {
			break
		}
	}
	if scanErr == nil {
		if _, err := io.ReadFull(stdout, pixels[:1]); err != io.EOF {
			scanErr = errors.New("decoder returned additional pixels or frames")
		}
	}
	if scanErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if scanErr != nil {
		return scanErr
	}
	if waitErr != nil {
		return errors.New("native frame decoder failed")
	}
	clock := decodeClock.FindAllSubmatch(stderr.buf.Bytes(), -1)
	if len(clock) != 1 || idx.TimeBase != "" && string(clock[0][1]) != idx.TimeBase {
		return errors.New("decoder clock disagrees with the index")
	}
	frames := decodeFrame.FindAllSubmatch(stderr.buf.Bytes(), -1)
	if len(frames) != len(idx.PTS) {
		return errors.New("decoder frame count disagrees with the index")
	}
	for n, f := range frames {
		if string(f[1]) != strconv.Itoa(n) || string(f[2]) != strconv.FormatInt(idx.PTS[n], 10) ||
			string(f[3]) != strconv.Itoa(idx.Width) || string(f[4]) != strconv.Itoa(idx.Height) {
			return errors.New("decoder timestamps or native dimensions disagree with the index")
		}
	}
	return nil
}

type probedFrame struct {
	MediaType string `json:"media_type"`
	Stream    int    `json:"stream_index"`
	PTS       *int64 `json:"pts"`
	BestPTS   *int64 `json:"best_effort_timestamp"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type probedVideo struct {
	Items []struct {
		Type string `json:"type"`
		videoPacket
		probedFrame
	} `json:"packets_and_frames"`
	Streams []struct {
		Index    int               `json:"index"`
		Type     string            `json:"codec_type"`
		Codec    string            `json:"codec_name"`
		Width    int               `json:"width"`
		Height   int               `json:"height"`
		PixFmt   string            `json:"pix_fmt"`
		TimeBase string            `json:"time_base"`
		Tags     map[string]string `json:"tags"`
		SideData []any             `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Tags map[string]string `json:"tags"`
	} `json:"format"`
	Chapters []any `json:"chapters"`
}

func (t *mediaTools) probeVideo(ctx context.Context, in string, data []byte, idx mediaIndex, layout mediaLayout, a audit, where string) error {
	out := cappedOutput{limit: 16 << 20}
	stderr := cappedOutput{limit: 1 << 16}
	cmd := t.command(ctx, "ffprobe", "-v", "error", "-threads", "1", "-err_detect", "explode",
		"-max_alloc", "268435456", "-protocol_whitelist", "file,pipe", "-enable_drefs", "0",
		"-f", "mov", "-show_streams", "-show_format", "-show_chapters", "-show_packets", "-show_frames",
		"-show_entries", "packet=pos,size:frame=media_type,stream_index,pts,best_effort_timestamp,width,height:stream=index,codec_name,codec_type,width,height,pix_fmt,time_base:stream_tags:stream_side_data:format_tags:chapter=id",
		"-of", "json", in)
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil || stderr.buf.Len() != 0 {
		return errors.New("video probe failed or exceeded its limits")
	}
	var result probedVideo
	if err := decodeJSON(out.buf.Bytes(), &result, false); err != nil {
		return errors.New("video probe returned invalid data")
	}
	if len(result.Streams) != 1 || len(result.Chapters) != 0 {
		a.finding(matchRule{clearance, "video-streams", "candidate must contain one silent video stream and no chapters"}, where)
		return errors.New("video stream layout is unsupported")
	}
	s := result.Streams[0]
	if s.Index != 0 || s.Type != "video" || s.Codec != "h264" || s.PixFmt != "yuv420p" ||
		s.Width != idx.Width || s.Height != idx.Height || s.TimeBase != idx.TimeBase || len(s.SideData) != 0 {
		return errors.New("video stream details are unsupported or disagree with the capture index")
	}
	a.mediaTags(result.Format.Tags, where+"/container-tags")
	a.mediaTags(s.Tags, where+"/stream-tags")
	var packets []videoPacket
	n := 0
	for _, item := range result.Items {
		switch item.Type {
		case "packet":
			packets = append(packets, item.videoPacket)
		case "frame":
			p := item.probedFrame
			if n >= len(idx.PTS) || p.MediaType != "video" || p.Stream != 0 ||
				p.PTS == nil || p.BestPTS == nil || *p.PTS != idx.PTS[n] || *p.BestPTS != idx.PTS[n] ||
				p.Width != idx.Width || p.Height != idx.Height {
				return errors.New("probed frame timestamps or dimensions disagree with the capture index")
			}
			n++
		default:
			return errors.New("unrecognized video probe entry")
		}
	}
	if n != len(idx.PTS) || len(packets) != n {
		return errors.New("probed packet or frame count disagrees with the capture index")
	}
	return a.videoPackets(data, packets, layout, where)
}

func (a audit) mediaTags(tags map[string]string, where string) {
	var keys []string
	for key := range tags {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for i, key := range keys {
		loc := fmt.Sprintf("%s/tag:%d", where, i+1)
		a.text([]byte(key), loc+"/key", 0)
		a.text([]byte(tags[key]), loc+"/value", 0)
	}
}
