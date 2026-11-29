package scrub

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"

	"automagik.si/lmark/internal/jcs"
)

// TextAsset is an inert source field and the relative name it carries in a
// judge request. Structured files are checked before the request is serialized.
type TextAsset struct {
	Path string
	Data []byte
}

// ScanJudgeText uses the publication dictionary and decoders on the exact
// request bytes and on the source fields in their original file formats. The
// caller sends these fields only as JSON data, never as rendered documents.
func ScanJudgeText(dictionary Dictionary, scannerDigest string, body []byte, assets []TextAsset) Report {
	c := newCandidate(Options{Dictionary: dictionary, ScannerDigest: scannerDigest})
	c.report.PolicyDigest = JudgeDictionaryPin(c.dict)
	c.report.Media = "withheld"
	if !digestRE.MatchString(scannerDigest) || len(assets) > maxItems || len(body) == 0 {
		c.audit("").gap("inventory", "request", "judge scan inputs are incomplete")
		return *c.report
	}
	a := c.audit(digest(body))
	a = a.asInert()
	a.json("request.json", body, "request", 0, false, false)
	for i, asset := range assets {
		loc := fmt.Sprintf("source:%d", i+1)
		a := c.audit(digest(asset.Data)).asInert()
		if !safePath(asset.Path) || !printable(asset.Data) {
			a.gap("uninspectable-text", loc, "source is not supported UTF-8 text")
			continue
		}
		a.text([]byte(asset.Path), loc+"/path", 0)
		switch strings.ToLower(path.Ext(asset.Path)) {
		case ".json", ".jsonl", ".map", ".html", ".htm":
			a.content(asset.Path, asset.Data, loc, 0, false, false)
		case ".css":
			a.text(asset.Data, loc, 0)
			a.css(asset.Data, loc)
		default:
			a.text(asset.Data, loc, 0)
		}
	}
	return *c.report
}

var (
	mediaMarkup = regexp.MustCompile(`(?i)<\s*(?:img|svg|picture|image|video|audio|track|embed|object|iframe)\b|!\[[^\]\n]*\][(\[]`)
	mediaToken  = regexp.MustCompile(`(?i)[^\s"'<>\x60(){}\[\]\\;,]+\.(?:png|jpe?g|gif|webp|avif|bmp|ico|tiff?|svg|mp4|m4v|webm|mkv|mov|avi|apng|mp3|ogg|wav|flac|woff2?|ttf)(?:[?#][^\s"'<>\x60(){}\[\]\\;,]*)?(?:$|[\s"'<>\x60(){}\[\]\\;,])`)
	coAuthor    = regexp.MustCompile(`(?i)\bco[- ]?authored[- ]?by\s*:`)
)

func (a audit) inertMedia(s, where string) {
	if coAuthor.MatchString(s) {
		a.finding(matchRule{identity, "co-author", "co-author attribution in judge text"}, where)
	}
	if mediaMarkup.MatchString(s) || mediaToken.MatchString(s) {
		a.finding(matchRule{clearance, "withheld-media-link", "judge text contains media markup or a media reference"}, where)
	}
	a.links([]byte(s), where, cssLink, webLink, markdownLink, markdownDefinition, sourceMapLink)
}

func (a audit) asInert() audit {
	a.inert = true
	a.ref = func(value, loc, _ string) {
		if u, err := url.Parse(value); err == nil && mediaFormat(strings.ToLower(path.Ext(u.Path)), nil) != "" {
			a.finding(matchRule{clearance, "withheld-media-link", "judge text references withheld media"}, loc)
		}
	}
	return a
}

// IdentityText detects direct literals eligible for blinding. The full scan
// still checks the retained bytes, including decoded forms, at staging.
func (d Dictionary) IdentityText(s string) bool {
	return coAuthor.MatchString(s) || anyTerm(strings.ToLower(s), d.Identity)
}

// WithheldMedia recognizes media names and file signatures for a text-only view.
func WithheldMedia(name string, data []byte) bool {
	return mediaFormat(strings.ToLower(path.Ext(name)), data) != ""
}

// ReadPrivateJSON uses the same strict, confined input contract as scrub plans.
func ReadPrivateJSON(root *os.Root, name string, value any) error {
	return protectedJSON(root, name, value)
}

// ReadPinned consumes a private regular file and checks its exact digest.
func ReadPinned(root *os.Root, name, pin string, limit int) ([]byte, error) {
	data, err := readFile(root, name, limit)
	if err != nil || !digestRE.MatchString(pin) || digest(data) != pin {
		return nil, errors.New("private file is unavailable or differs from its pin")
	}
	return data, nil
}

// JudgePolicyPin binds the pinned scanner implementation and its dictionary.
func JudgePolicyPin(dictionary Dictionary, scannerDigest string) string {
	pin, _ := jcs.SHA256Key(struct {
		Scanner string
		Version string
		Terms   Dictionary
	}{scannerDigest, policyVersion, dictionary.normalized()})
	return pin
}

// JudgeDictionaryPin identifies the normalized dictionary in a judge scan.
func JudgeDictionaryPin(dictionary Dictionary) string {
	pin, _ := jcs.SHA256Key(dictionary.normalized())
	return pin
}

// ClearedJudgeReport checks the version, scanner, and normalized policy in a
// persisted exit-zero scan receipt.
func ClearedJudgeReport(report Report, scannerDigest, policyDigest string) bool {
	return report.Version == scannerVersion && report.PolicyVersion == policyVersion &&
		report.ScannerDigest == scannerDigest && report.PolicyDigest == policyDigest &&
		report.Exit == 0 && len(report.Findings) == 0 && report.Media == "withheld"
}
