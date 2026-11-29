package scrub

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"automagik.si/lmark/internal/schema"
)

const (
	maxFile  = 64 << 20
	maxScan  = 512 << 20
	maxItems = 4096
	maxDepth = 12
)

type Finding struct {
	Class    string `json:"class"`
	Rule     string `json:"rule"`
	Artifact string `json:"artifact_sha256,omitempty"`
	Location string `json:"location"`
	Reason   string `json:"reason"`
}

type scanner struct {
	dict      Dictionary
	report    *Report
	remaining int
	files     int
}

type audit struct {
	*scanner
	sum       string
	ref       func(string, string, string)
	inert     bool
	seen      map[string]bool
	mockPaths bool
}

func (a audit) add(class, rule, where, reason string, code int) {
	if code > a.report.Exit {
		a.report.Exit = code
	}
	key := rule + "\x00" + where
	if a.seen[key] || len(a.report.Findings) >= maxItems {
		return
	}
	a.seen[key] = true
	a.report.Findings = append(a.report.Findings, Finding{class, rule, a.sum, where, reason})
}

func (a audit) finding(rule matchRule, where string) {
	a.add(rule.class, rule.id, where, rule.reason, 1)
}

func (a audit) gap(rule, where, reason string) {
	a.add("scanner", rule, where, reason, 2)
}

// A validated binary representation is expected to have high entropy. Its
// serialized form still receives every literal and credential-format check.
func (a audit) serializedValue(value []byte, where string) {
	a.dict.match(string(value), a.mockPaths, func(rule matchRule) {
		if rule.id != "credential-entropy" {
			a.finding(rule, where)
		}
	})
}

func (a audit) budget(data []byte, where string, depth int) bool {
	if depth > maxDepth || len(data) > maxFile || len(data) > a.remaining {
		a.gap("decoding-limit", where, "scanner decoding limit reached")
		return false
	}
	a.remaining -= len(data)
	return true
}

var (
	jsEscape           = regexp.MustCompile(`\\(?:u\{[0-9a-fA-F]{1,6}\}|u[0-9a-fA-F]{4}|x[0-9a-fA-F]{2}|[/\\])`)
	percentEscape      = regexp.MustCompile(`(?:%[0-9A-Fa-f]{2})+`)
	base64Token        = regexp.MustCompile(`[A-Za-z0-9+/_-]{8,}={0,2}`)
	dataLink           = regexp.MustCompile(`(?i)data:(?:[a-z0-9+./;=_-]*),[^\s"'<>\x60)\]]*`)
	webLink            = regexp.MustCompile(`(?i)https?://[^\s"'<>\x60)\]]+`)
	markdownLink       = regexp.MustCompile(`!?\[[^\]\n]*\]\(\s*<?([^\s)>]+)`)
	markdownDefinition = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*<?([^\s>]+)`)
	sourceMapLink      = regexp.MustCompile(`(?mi)[#@]\s*sourceMappingURL\s*=\s*([^\s*]+)`)
)

func unescapeJS(s string) string {
	return jsEscape.ReplaceAllStringFunc(s, func(s string) string {
		if len(s) == 2 {
			return s[1:]
		}
		n, err := strconv.ParseUint(strings.Trim(s[2:], "{}"), 16, 32)
		if err != nil || !utf8.ValidRune(rune(n)) {
			return s
		}
		return string(rune(n))
	})
}

func decode64(s string) ([]byte, error) {
	s = strings.NewReplacer("\r", "", "\n", "").Replace(s)
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := encoding.Strict().DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("invalid base64")
}

func printable(s []byte) bool {
	if !utf8.Valid(s) {
		return false
	}
	return strings.IndexFunc(string(s), func(r rune) bool { return !unicode.IsPrint(r) && r != '\n' && r != '\r' && r != '\t' }) < 0
}

func (a audit) text(data []byte, where string, depth int) {
	if !a.budget(data, where, depth) {
		return
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) != -1 {
		a.gap("uninspectable-text", where, "text is not supported UTF-8")
		return
	}
	s := string(data)
	a.dict.match(s, a.mockPaths, func(rule matchRule) { a.finding(rule, where) })
	if a.inert {
		a.inertMedia(s, where)
	}
	if decoded := html.UnescapeString(s); decoded != s {
		a.text([]byte(decoded), where+"/entity", depth+1)
	}
	if decoded := unescapeJS(s); decoded != s {
		a.text([]byte(decoded), where+"/escape", depth+1)
	}
	if decoded := percentEscape.ReplaceAllStringFunc(s, func(v string) string {
		b, _ := url.PathUnescape(v)
		return b
	}); decoded != s {
		a.text([]byte(decoded), where+"/url-escape", depth+1)
	}
	for i, match := range dataLink.FindAllStringIndex(s, -1) {
		// An absolute URL can contain a data fragment as ordinary text. A
		// complete data URI is also inspected wherever it occurs in text.
		a.data(s[match[0]:match[1]], where+fmt.Sprintf("/embedded:%d", i+1), depth+1)
	}
	for i, part := range base64Token.FindAllStringIndex(s, -1) {
		token := s[part[0]:part[1]]
		b, err := decode64(token)
		if err == nil {
			a.encodedMedia(b, where)
		}
		if err == nil && len(b) >= 6 && printable(b) {
			a.text(b, where+fmt.Sprintf("/base64:%d", i+1), depth+1)
		}
		if len(token) >= 12 && hexToken.MatchString(token) {
			if b, err := hex.DecodeString(token); err == nil {
				a.encodedMedia(b, where)
				if printable(b) {
					a.text(b, where+fmt.Sprintf("/hex:%d", i+1), depth+1)
				}
			}
		}
	}
}

func (a audit) encodedMedia(b []byte, where string) {
	if mediaFormat("", b) == "" {
		return
	}
	if a.inert {
		a.finding(matchRule{clearance, "encoded-media", "judge text contains an encoded media signature"}, where)
		return
	}
	a.add(clearance, "media-unavailable", where, "embedded media has no complete frame inspection", 2)
}

func (a audit) data(value, where string, depth int) {
	spec, body, ok := strings.Cut(value[5:], ",")
	if !ok {
		a.gap("decode", where, "malformed data URL")
		return
	}
	media, params, _ := strings.Cut(strings.ToLower(spec), ";")
	base64Encoded := false
	for arg := range strings.SplitSeq(params, ";") {
		switch arg {
		case "", "charset=utf-8", "charset=us-ascii":
		case "base64":
			base64Encoded = true
		default:
			a.gap("decode", where, "unsupported data URL encoding")
			return
		}
	}
	unescaped, err := url.PathUnescape(body)
	b := []byte(unescaped)
	if err == nil && base64Encoded {
		b, err = decode64(unescaped)
	}
	if err != nil {
		a.gap("decode", where, "malformed data URL encoding")
		return
	}
	extension, ok := map[string]string{
		"": ".txt", "text/plain": ".txt", "text/html": ".html", "text/css": ".css", "text/markdown": ".md",
		"application/json": ".json", "application/octet-stream": "", "image/png": ".png",
		"image/jpeg": ".jpg", "image/gif": ".gif", "image/svg+xml": ".svg", "image/webp": ".webp",
		"video/mp4": ".mp4", "video/webm": ".webm", "application/zip": ".zip", "application/gzip": ".gz",
	}[media]
	if !ok {
		a.gap("decode", where, "unsupported data URL type")
		return
	}
	a.content("embedded"+extension, b, where, depth, false, false)
}

type schemaNode map[string]any

var recordSchema = syncRecordSchema()

func syncRecordSchema() schemaNode {
	var node schemaNode
	if err := json.Unmarshal(schema.JSON(), &node); err != nil {
		panic("invalid embedded measurements schema")
	}
	for group, positions := range map[string]map[string]string{
		"versions":    {"runner_commit": "^[0-9a-f]{40}$"},
		"serving":     {"engine_commit": "^[0-9a-f]{40}$"},
		"environment": {"image_digest": "^sha256:[0-9a-f]{64}$"},
	} {
		for field, pattern := range positions {
			groupNode := node["properties"].(map[string]any)[group].(map[string]any)
			groupNode["properties"].(map[string]any)[field].(map[string]any)["pattern"] = pattern
		}
	}
	return node
}

func (n schemaNode) resolve() schemaNode {
	ref, _ := n["$ref"].(string)
	if !strings.HasPrefix(ref, "#/") {
		return n
	}
	p := recordSchema
	for key := range strings.SplitSeq(ref[2:], "/") {
		m, _ := p[key].(map[string]any)
		p = m
	}
	return p
}

func (n schemaNode) child(key string) schemaNode {
	props, _ := n.resolve()["properties"].(map[string]any)
	child, _ := props[key].(map[string]any)
	return child
}

func (n schemaNode) items() schemaNode {
	items, _ := n.resolve()["items"].(map[string]any)
	return items
}

func (n schemaNode) permitsDigest(value string) bool {
	p, _ := n.resolve()["pattern"].(string)
	switch p {
	case "^sha256:[0-9a-f]{64}$":
		return digestRE.MatchString(value)
	case "^[0-9a-f]{64}$":
		return len(value) == 64 && value == strings.ToLower(value) && hexToken.MatchString(value)
	case "^[0-9a-f]{40}$":
		return len(value) == 40 && value == strings.ToLower(value) && hexToken.MatchString(value)
	}
	return false
}

type jsonScan struct {
	audit
	dec         *json.Decoder
	masked      []byte
	base, where string
	depth       int
}

func (a audit) json(name string, b []byte, where string, depth int, jsonLines, measurements bool) {
	if !a.budget(b, where, depth) {
		return
	}
	if !utf8.Valid(b) {
		a.gap("decode", where, "invalid JSON text encoding")
		return
	}
	if jsonLines {
		for i, line := range bytes.Split(b, []byte("\n")) {
			if len(bytes.TrimSpace(line)) != 0 {
				a.json(name, line, fmt.Sprintf("%s/line:%d", where, i+1), depth+1, false, false)
			}
		}
		return
	}
	var declared schemaNode
	if measurements {
		declared = recordSchema
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	j := jsonScan{a, dec, bytes.Clone(b), name, where, depth}
	if err := j.value(declared, "", where, 0); err != nil || j.dec.Decode(new(any)) != io.EOF {
		a.gap("decode", where, "invalid JSON or duplicate keys")
	}
	// Inspect the serialized form as well as decoded keys and strings. Only
	// validated digest tokens in the measurements schema have been masked.
	a.text(j.masked, where+"/raw", depth+1)
}

func (j jsonScan) value(n schemaNode, key, where string, level int) error {
	if level > 128 {
		return fmt.Errorf("JSON nesting limit")
	}
	start := j.dec.InputOffset()
	token, err := j.dec.Token()
	if err != nil {
		return err
	}
	switch v := token.(type) {
	case string:
		switch key {
		case "encoding", "transferEncoding", "contentEncoding":
			switch strings.ToLower(v) {
			case "", "identity", "utf8", "utf-8", "ascii", "us-ascii", "base64", "base64url", "hex":
			default:
				j.gap("decode", where, "declared text encoding is unsupported")
			}
		case "sourceRoot":
			if v != "" && strings.HasSuffix(j.base, ".map") {
				j.gap("decode", where, "source map root resolution is unsupported")
			}
		}
		if n.permitsDigest(v) {
			for i := j.dec.InputOffset() - 1; i >= start; i-- {
				c := j.masked[i]
				j.masked[i] = ' '
				if c == '"' && i != j.dec.InputOffset()-1 && (i == 0 || j.masked[i-1] != '\\') {
					break
				}
			}
		} else {
			j.text([]byte(v), where, j.depth+1)
		}
		if j.ref != nil && (strings.HasSuffix(strings.ToLower(key), "_url") ||
			key == "url" || key == "href" || key == "src" || key == "poster" ||
			key == "sourceMappingURL" || strings.HasSuffix(j.base, ".map") && key == "sources") {
			j.ref(v, where, "")
		}
	case json.Delim:
		if v != '{' && v != '[' {
			return fmt.Errorf("unexpected JSON token")
		}
		seen := map[string]bool{}
		for i := 1; j.dec.More(); i++ {
			loc := fmt.Sprintf("%s/%d", where, i)
			if v == '[' {
				if err := j.value(n.items(), key, loc, level+1); err != nil {
					return err
				}
				continue
			}
			k, err := j.dec.Token()
			child, ok := k.(string)
			if err != nil || !ok || seen[child] {
				return fmt.Errorf("duplicate or invalid JSON key")
			}
			seen[child] = true
			j.text([]byte(child), loc+"/key", j.depth+1)
			if err := j.value(n.child(child), child, loc, level+1); err != nil {
				return err
			}
		}
		_, err = j.dec.Token()
	}
	return err
}

func safePath(name string) bool {
	return name != "." && name != "" && !strings.HasPrefix(name, "/") && path.Clean(name) == name &&
		name != ".." && !strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\\x00\r\n") &&
		utf8.ValidString(name)
}
