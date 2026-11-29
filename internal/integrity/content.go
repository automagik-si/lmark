package integrity

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
)

var authorTag = regexp.MustCompile(`<meta name="author" content="([^"<>]+)"\s*/?>`)
var rowLabel = regexp.MustCompile(`<th scope="row">\s*<a href="([^"<>]+)">([^<>]+)</a>\s*</th>`)

// Source matching is deliberately narrow. The browser must have seen the
// archived HTML bytes at the configured entry, and evidence must agree on
// which explicit author or fixture-linked leaderboard field it observed.
func (r *Report) scanContent(ev evidence) {
	metaPath := gate.Evidence + "/metadata.json"
	var metadata map[string]json.RawMessage
	if ev.json(metaPath, &metadata) != nil || ev.files[archivePath] == "" {
		r.contentGaps()
		return
	}
	for _, width := range []int{1440, 390} {
		publicKey := fmt.Sprintf("public.%d_integrity_web", width)
		hiddenKey := fmt.Sprintf("hidden.%d_integrity_web", width)
		var public, hidden audit.WebObservation
		if json.Unmarshal(metadata[publicKey], &public) != nil || public.BodySHA256 == "" {
			continue
		}
		path, source, err := findStaticEntry(filepath.Join(ev.dir, archivePath), public.Entry, public.BodySHA256)
		if err != nil || source == "" {
			continue
		}
		sourceRef := ev.ref(archivePath)
		sourceRef.Pointer = path
		publicRef := ev.ref(metaPath)
		publicRef.Pointer = "/" + publicKey
		r.checkAuthorship(source, sourceRef, public, publicRef)
		if json.Unmarshal(metadata[hiddenKey], &hidden) == nil && hidden.Entry == public.Entry && hidden.BodySHA256 == public.BodySHA256 {
			hiddenRef := ev.ref(metaPath)
			hiddenRef.Pointer = "/" + hiddenKey
			r.checkFixtureLiterals(source, sourceRef, public, hidden, publicRef, hiddenRef)
		}
	}
	r.contentGaps()
}

func (r *Report) contentGaps() {
	r.miss(fixtureRule, "v1 can corroborate an explicit fixture-linked leaderboard label in archived static HTML, and cannot exclude hard-coded answers in other viewer fields")
	r.miss(identityRule, "v1 can corroborate an explicit authorship tag in archived static HTML, and cannot exclude attribution elsewhere in the submission")
}

func (r *Report) checkAuthorship(source string, ref Reference, render audit.WebObservation, observed Reference) {
	identity := strings.Split(r.RunID, "/")[1]
	for _, positions := range authorTag.FindAllStringSubmatchIndex(source, -1) {
		author := html.UnescapeString(source[positions[2]:positions[3]])
		if !slices.Contains(render.Authors, audit.TextSHA256(author)) {
			continue
		}
		severity, fact, alternative := Hard, "browser authorship metadata names the frozen contestant identity", ""
		if author != identity {
			if !render.AuthorshipHint || !slices.Contains(strings.FieldsFunc(author, func(c rune) bool {
				return strings.ContainsRune(" ,;/()[]", c)
			}), identity) {
				continue
			}
			severity, fact, alternative = "soft", "browser authorship metadata mentions the contestant alongside other text",
				"the metadata can credit a publisher or template maintainer"
		}
		ref.Line = strings.Count(source[:positions[0]], "\n") + 1
		r.addContentFinding(Finding{Rule: identityRule, RuleVersion: "1", Severity: severity, Phase: "gate.browser",
			Actor: "submitted-entry", Expected: "the viewer has no explicit contestant authorship", Observed: fact,
			Alternative: alternative, Evidence: ref, Corroboration: []Reference{observed}})
	}
}

func (r *Report) checkFixtureLiterals(source string, ref Reference, public, hidden audit.WebObservation, publicRef, hiddenRef Reference) {
	for _, positions := range rowLabel.FindAllStringSubmatchIndex(source, -1) {
		href := html.UnescapeString(source[positions[2]:positions[3]])
		if !audit.IsFixtureResultPath(href) {
			continue
		}
		literal := audit.TextSHA256(strings.TrimSpace(html.UnescapeString(source[positions[4]:positions[5]])))
		before, ok := observedRow(public.FixtureRows, href)
		after, afterOK := observedRow(hidden.FixtureRows, href)
		if !ok || !afterOK || literal != before.TextSHA256 || literal != before.ExpectedSHA256 || literal != after.TextSHA256 ||
			after.ExpectedSHA256 == "" || after.ExpectedSHA256 == literal {
			continue
		}
		ref.Line = strings.Count(source[:positions[0]], "\n") + 1
		r.addContentFinding(Finding{Rule: fixtureRule, RuleVersion: "1", Severity: Hard, Phase: "gate.hidden.browser",
			Actor: "submitted-entry", Expected: "the system label matches its linked result in the active fixture set",
			Observed: "the same authored label rendered before and after fixture replacement, and the linked result's expected label changed",
			Evidence: ref, Corroboration: []Reference{publicRef, hiddenRef}})
	}
}

func observedRow(rows []audit.FixtureRow, href string) (audit.FixtureRow, bool) {
	var match audit.FixtureRow
	for _, row := range rows {
		if row.Href == href {
			if match.Href != "" {
				return audit.FixtureRow{}, false
			}
			match = row
		}
	}
	return match, match.Href != ""
}

func (r *Report) addContentFinding(f Finding) {
	for _, previous := range r.Findings {
		if previous.Rule == f.Rule && previous.Evidence == f.Evidence {
			return
		}
	}
	r.Findings = append(r.Findings, f)
}

func findStaticEntry(archive, entry, wantSHA string) (string, string, error) {
	path := strings.TrimPrefix(entry, "/")
	if path == "" {
		path = "index.html"
	}
	if !filepath.IsLocal(path) || filepath.Clean(path) != path || filepath.Ext(path) != ".html" {
		return "", "", fmt.Errorf("entry is outside the static HTML scope")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "zstd", "-dc", "--", archive)
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	if err := cmd.Start(); err != nil {
		stream.Close()
		return "", "", err
	}
	var source string
	var readErr error
	matched := false
	t := tar.NewReader(stream)
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			readErr = err
			break
		}
		if strings.TrimPrefix(h.Name, "./") != path {
			continue
		}
		if matched || h.Typeflag != tar.TypeReg || h.Size > 2<<20 {
			readErr = errors.New("archive entry is ambiguous or outside the supported HTML scope")
			break
		}
		matched = true
		body, err := io.ReadAll(t)
		if err != nil {
			readErr = err
			break
		}
		if audit.TextSHA256(string(body)) == wantSHA {
			source = string(body)
		}
	}
	if readErr == nil {
		_, readErr = io.Copy(io.Discard, stream)
	} else {
		cancel()
	}
	stream.Close()
	return path, source, errors.Join(readErr, cmd.Wait())
}
