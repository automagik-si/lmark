package scrub

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
	htmlscan "golang.org/x/net/html"
)

func readBounded(r io.Reader, limit int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err == nil && len(b) > limit {
		err = errors.New("input exceeds limit")
	}
	return b, err
}

var (
	ompViewer = regexp.MustCompile(`^https://build\.stencil\.so/web/omp/19\.2\.1/export-viewer-([a-f0-9]{64})\.js$`)
	pngMagic  = []byte("\x89PNG\r\n\x1a\n")
	mediaExt  = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".bmp", ".ico", ".tif", ".tiff",
		".svg", ".mp4", ".m4v", ".webm", ".mkv", ".mov", ".avi", ".apng", ".mp3", ".ogg", ".wav", ".flac"}
	cssLink        = regexp.MustCompile(`(?i)(?:url\(\s*["']?|@import\s*["']|(?:image-set|src)\(\s*["'])([^\s"')]+)`)
	markdownActive = regexp.MustCompile(`(?i)<\s*/?\s*(?:script|style|svg|iframe|object|embed|audio|video|img|link|base|meta|form|source|picture|input|a|track|body|image)[\s/>]`)
)

func mediaFormat(ext string, b []byte) string {
	switch {
	case bytes.HasPrefix(b, pngMagic):
		return ".png"
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return ".jpg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return ".gif"
	case len(b) >= 12 && (string(b[4:8]) == "ftyp" || string(b[:4]) == "RIFF"):
		return ".media"
	case bytes.HasPrefix(b, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return ".webm"
	case slices.Contains(mediaExt, ext):
		return ext
	}
	return ""
}

func (a audit) content(name string, b []byte, where string, depth int, replay, measurements bool) {
	if depth > maxDepth || a.files >= maxItems || len(b) > a.remaining || len(b) > maxFile {
		a.gap("decoding-limit", where, "scanner traversal limit reached")
		return
	}
	a.files++
	ext := strings.ToLower(path.Ext(name))
	if media := mediaFormat(ext, b); media != "" {
		a.add(clearance, "media-unavailable", where, "media clearance unavailable", 2)
		a.media(media, b, where, depth+1)
		return
	}
	switch {
	case bytes.HasPrefix(b, []byte("PK\x03\x04")), bytes.HasPrefix(b, []byte("PK\x05\x06")), ext == ".zip":
		a.archive(name, b, where, depth+1, "zip")
	case bytes.HasPrefix(b, []byte{0x1f, 0x8b}), ext == ".gz", ext == ".tgz":
		a.compressed(name, b, where, depth+1, "gzip")
	case bytes.HasPrefix(b, []byte{0x28, 0xb5, 0x2f, 0xfd}), ext == ".zst":
		a.compressed(name, b, where, depth+1, "zstd")
	case len(b) > 262 && string(b[257:262]) == "ustar", ext == ".tar":
		a.archive(name, b, where, depth+1, "tar")
	case ext == ".json", ext == ".map", ext == ".jsonl", measurements:
		a.json(name, b, where, depth, ext == ".jsonl", measurements)
	case ext == ".html", ext == ".htm", htmlLike(b):
		a.html(name, b, where, depth, replay)
	case ext == ".md", ext == ".markdown":
		a.text(b, where, depth)
		if markdownActive.Match(b) {
			a.gap("active-markup", where, "active HTML in Markdown is unsupported")
		}
		if bytes.Count(b, []byte("](")) > len(markdownLink.FindAll(b, -1)) || bytes.Contains(b, []byte(`\]`)) {
			a.gap("decode", where, "complex Markdown link syntax is unsupported")
		}
		a.links(b, where, markdownLink, markdownDefinition, webLink)
	case ext == ".css":
		a.text(b, where, depth)
		a.css(b, where)
	case ext == ".js", ext == ".mjs", ext == ".cjs":
		a.text(b, where, depth)
		a.links(b, where, sourceMapLink, webLink)
		a.gap("active-source", where, "standalone executable source coverage is unavailable")
	case ext == "", ext == ".txt", ext == ".csv", ext == ".tsv", ext == ".vtt", ext == ".srt":
		a.text(b, where, depth)
		a.links(b, where, webLink)
	default:
		a.gap("unsupported-format", where, "artifact format is unsupported")
		a.text(b, where, depth)
	}
}

func htmlLike(b []byte) bool {
	start := strings.ToLower(string(bytes.TrimSpace(b)[:min(32, len(bytes.TrimSpace(b)))]))
	return strings.HasPrefix(start, "<!doctype html") || strings.HasPrefix(start, "<html")
}

func (a audit) links(b []byte, where string, patterns ...*regexp.Regexp) {
	if a.ref == nil {
		return
	}
	for _, pattern := range patterns {
		for i, m := range pattern.FindAllSubmatch(b, -1) {
			a.ref(string(m[len(m)-1]), fmt.Sprintf("%s/link:%d", where, i+1), "")
		}
	}
}

func (a audit) css(b []byte, where string) {
	lower := bytes.ToLower(b)
	if bytes.ContainsAny(lower, "\\") || bytes.Contains(lower, []byte("image-set(")) {
		a.gap("css-encoding", where, "CSS with escaped or compound dependencies is unsupported")
	}
	if checked := a.ref; checked != nil {
		a.ref = func(value, location, _ string) { checked(value, location, localDependency) }
	}
	a.links(b, where, cssLink, sourceMapLink)
}

const localDependency = "local-only"

func (a audit) html(name string, b []byte, where string, depth int, replay bool) {
	// With the pinned replay exporter, only its three integrity-pinned
	// scripts may execute. Judge source is retained only as inert JSON data.
	raw := bytes.Clone(b)
	z := htmlscan.NewTokenizer(bytes.NewReader(b))
	z.SetMaxBuf(maxFile)
	var active, scriptType string
	var ompPayload bool
	offset := 0
	for i := 1; ; i++ {
		kind := z.Next()
		loc := fmt.Sprintf("%s/html:%d", where, i)
		start := offset
		offset += len(z.Raw())
		switch kind {
		case htmlscan.ErrorToken:
			if z.Err() != io.EOF {
				a.gap("decode", loc, "HTML tokenization failed")
			}
			a.text(raw, where+"/raw", depth)
			return
		case htmlscan.StartTagToken, htmlscan.SelfClosingTagToken:
			t := z.Token()
			attrs := map[string]string{}
			for _, attr := range t.Attr {
				if _, duplicate := attrs[attr.Key]; duplicate {
					a.gap("decode", loc, "duplicate HTML attribute")
				}
				attrs[attr.Key] = attr.Val
			}
			if t.Data == "script" {
				scriptType = strings.ToLower(attrs["type"])
				ompPayload = replay && scriptType == "application/json" && attrs["id"] == "session-data" && attrs["src"] == ""
			}
			scriptRef := replay && t.Data == "script" && attrs["src"] != "" && attrs["integrity"] != ""
			switch t.Data {
			case "script":
				if !a.inert && scriptType != "application/json" && !scriptRef && !(replay && attrs["src"] == "") {
					a.gap("active-markup", loc, "executable HTML dependency is unsupported")
				}
			case "base", "form", "math":
				if !a.inert {
					a.gap("active-markup", loc, "active or nested HTML dependency is unsupported")
				}
			case "iframe", "frame", "object", "embed", "svg":
				a.gap("active-markup", loc, "active or nested HTML dependency is unsupported")
			case "img", "image", "video", "audio", "picture":
				a.add(clearance, "media-unavailable", loc, "media clearance unavailable", 2)
			}
			if t.Data == "input" && strings.EqualFold(attrs["type"], "image") {
				a.add(clearance, "media-unavailable", loc, "media clearance unavailable", 2)
			}
			if t.Data == "meta" && attrs["http-equiv"] != "" {
				a.gap("active-markup", loc, "HTTP-equivalent metadata is unsupported")
			}
			for n, attr := range t.Attr {
				attrLoc := fmt.Sprintf("%s/attribute:%d", loc, n+1)
				attrText := []byte(attr.Val)
				var protocolValue []byte
				switch {
				case scriptRef && attr.Key == "integrity" && validSRI(attr.Val):
					protocolValue = attrText
				case scriptRef && attr.Key == "src":
					if parts := ompViewer.FindSubmatch(attrText); len(parts) == 2 {
						protocolValue = parts[1]
					}
				}
				if len(protocolValue) != 0 {
					// The link checker separately requires the exact URL and digest.
					a.serializedValue(protocolValue, attrLoc)
					mask(raw[start:offset], protocolValue)
					masked := bytes.Clone(attrText)
					mask(masked, protocolValue)
					attrText = masked
				}
				a.text(attrText, attrLoc, depth+1)
				switch attr.Key {
				case "href", "src", "poster", "cite", "longdesc", "action", "formaction", "data", "background", "manifest", "profile":
					if a.ref != nil && !(attr.Key == "data" && t.Data != "object") {
						var sri string
						if scriptRef {
							sri = attrs["integrity"]
						} else if t.Data != "a" && t.Data != "area" && attr.Key != "cite" && attr.Key != "longdesc" {
							sri = localDependency
						}
						a.ref(attr.Val, attrLoc, sri)
					}
				case "style":
					a.css([]byte(attr.Val), attrLoc)
				case "srcset", "imagesrcset", "ping", "srcdoc":
					a.gap("active-markup", attrLoc, "compound HTML dependency is unsupported")
				default:
					if strings.HasPrefix(attr.Key, "on") && !replay && !a.inert {
						a.gap("active-markup", attrLoc, "HTML event handler is unsupported")
					}
				}
			}
			active = t.Data
		case htmlscan.TextToken:
			content := z.Text()
			switch active {
			case "script":
				if ompPayload {
					encoded := bytes.TrimSpace(content)
					decoded, err := decode64(string(encoded))
					if err != nil || !json.Valid(decoded) {
						a.gap("decode", loc, "OMP replay payload is not valid base64 JSON")
						continue
					}
					a.serializedValue(encoded, loc)
					mask(raw[start:offset], encoded)
					a.json(name, decoded, loc, depth+1, false, false)
				} else if scriptType == "application/json" {
					a.json(name, content, loc, depth+1, false, false)
				}
			case "style":
				a.css(content, loc)
			default:
				a.text(content, loc, depth+1)
			}
		case htmlscan.EndTagToken:
			active = ""
		}
	}
}

func mask(b, value []byte) {
	if i := bytes.Index(b, value); i >= 0 {
		for j := range value {
			b[i+j] = ' '
		}
	}
}

func validSRI(value string) bool {
	algorithm, encoded, ok := strings.Cut(value, "-")
	b, err := decode64(encoded)
	return ok && err == nil && map[string]int{"sha256": 32, "sha384": 48, "sha512": 64}[algorithm] == len(b) && len(b) != 0
}

func (a audit) compressed(name string, b []byte, where string, depth int, kind string) {
	if !a.budget(b, where, depth) {
		return
	}
	var input io.Reader
	switch kind {
	case "gzip":
		r, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			a.gap("decode", where, "compression decoder failed")
			return
		}
		defer r.Close()
		a.text([]byte(r.Name+"\n"+r.Comment), where+"/metadata", depth+1)
		if len(r.Extra) != 0 {
			a.text(r.Extra, where+"/extra", depth+1)
		}
		r.Multistream(false)
		// The default gzip reader permits concatenated members. A single
		// header was inspected above, so check for unconsumed input.
		source := bytes.NewReader(b)
		if err := r.Reset(source); err != nil {
			a.gap("decode", where, "compression decoder failed")
			return
		}
		r.Multistream(false)
		out, err := readBounded(r, min(maxFile, a.remaining))
		if err != nil || source.Len() != 0 {
			a.gap("decode", where, "compressed payload is corrupt, truncated or has extra members")
			return
		}
		a.content(uncompressedName(name), out, where+"/decoded", depth+1, false, false)
		return
	case "zstd":
		for i := range 16 {
			if bytes.Contains(b, []byte{byte(0x50 + i), 0x2a, 0x4d, 0x18}) {
				a.gap("decode", where, "Zstandard skippable frames are unsupported")
				return
			}
		}
		r, err := zstd.NewReader(bytes.NewReader(b), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxFile))
		if err != nil {
			a.gap("decode", where, "compression decoder failed")
			return
		}
		defer r.Close()
		input = r
	}
	out, err := readBounded(input, min(maxFile, a.remaining))
	if err != nil {
		a.gap("decode", where, "compression decoder failed or exceeded its limit")
		return
	}
	a.content(uncompressedName(name), out, where+"/decoded", depth+1, false, false)
}

func uncompressedName(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".tgz") {
		return strings.TrimSuffix(name, path.Ext(name)) + ".tar"
	}
	return strings.TrimSuffix(name, path.Ext(name))
}

type member struct {
	name       string
	data       []byte
	where      string
	references []reference
}

type reference struct{ value, location, sri string }

func (a audit) archive(name string, b []byte, where string, depth int, format string) {
	if !a.budget(b, where, depth) {
		return
	}
	members := map[string]*member{}
	dirs := map[string]bool{}
	var ordered []*member
	add := func(name string, mode fs.FileMode, read func() ([]byte, error)) bool {
		loc := fmt.Sprintf("%s/member:%d", where, len(members)+len(dirs)+1)
		if len(members)+len(dirs) >= maxItems {
			a.gap("decoding-limit", loc, "archive member limit reached")
			return false
		}
		if mode.IsDir() {
			name = strings.TrimSuffix(name, "/")
		}
		a.text([]byte(name), loc+"/path", depth+1)
		if !safePath(name) || members[name] != nil || dirs[name] {
			a.gap("archive-path", loc, "archive path escapes or is duplicated")
			return false
		}
		if mode.IsDir() {
			dirs[name] = true
			return true
		}
		if !mode.IsRegular() {
			a.gap("archive-member", loc, "linked or special archive member")
			return false
		}
		data, err := read()
		if err != nil || !a.budget(data, loc, depth) {
			a.gap("decode", loc, "archive member is unreadable")
			return false
		}
		m := &member{name: name, data: data, where: loc}
		members[name] = m
		ordered = append(ordered, m)
		return true
	}
	switch format {
	case "zip":
		r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil || !zipLayout(b, r) {
			a.gap("decode", where, "ZIP contains unsupported or unaccounted records")
			return
		}
		a.text([]byte(r.Comment), where+"/metadata", depth+1)
		for i, file := range r.File {
			loc := fmt.Sprintf("%s/zip-metadata:%d", where, i+1)
			a.text([]byte(file.Comment), loc, depth+1)
			if file.NonUTF8 || !zipMetadata(file.Extra) {
				a.gap("archive-metadata", loc, "ZIP metadata encoding is unsupported")
			}
			if !add(file.Name, file.Mode(), func() ([]byte, error) {
				f, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer f.Close()
				return readBounded(f, min(a.remaining, maxFile))
			}) {
				break
			}
		}
	case "tar":
		source := bytes.NewReader(b)
		r := tar.NewReader(source)
		for i := 1; ; i++ {
			h, err := r.Next()
			if err == io.EOF {
				if !allZero(b[len(b)-source.Len():]) {
					a.gap("archive-trailer", where, "unexpected bytes follow TAR archive")
				}
				break
			}
			if err != nil {
				a.gap("decode", where, "TAR decoder failed")
				break
			}
			loc := fmt.Sprintf("%s/tar-metadata:%d", where, i)
			a.text([]byte(h.Uname+"\n"+h.Gname), loc, depth+1)
			if len(h.PAXRecords) != 0 {
				var keys []string
				for k := range h.PAXRecords {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				for _, k := range keys {
					a.text([]byte(k+"="+h.PAXRecords[k]), loc, depth+1)
				}
			}
			if !add(h.Name, h.FileInfo().Mode(), func() ([]byte, error) { return readBounded(r, min(a.remaining, maxFile)) }) {
				break
			}
		}
	}
	for _, m := range ordered {
		for p := path.Dir(m.name); p != "."; p = path.Dir(p) {
			if members[p] != nil {
				a.gap("archive-path", m.where, "archive file also used as a directory")
			}
		}
		child := a
		child.ref = func(value, location, sri string) {
			m.references = append(m.references, reference{value, location, sri})
		}
		child.content(m.name, m.data, m.where, depth+1, false, false)
		for _, ref := range m.references {
			if dest, local := localLink(m.name, ref.value); local {
				if members[dest] == nil {
					a.finding(matchRule{clearance, "undeclared-link", "archive dependency is outside its inventory"}, ref.location)
				}
			} else if a.ref != nil {
				a.ref(ref.value, ref.location, ref.sri)
			}
		}
	}
}

func zipMetadata(b []byte) bool {
	for len(b) >= 4 {
		id, size := binary.LittleEndian.Uint16(b), int(binary.LittleEndian.Uint16(b[2:]))
		b = b[4:]
		if len(b) < size || !slices.Contains([]uint16{0x0001, 0x5455, 0x000a, 0x7875}, id) {
			return false
		}
		b = b[size:]
	}
	return len(b) == 0
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

func localLink(from, value string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(value, "//") || strings.ContainsAny(u.Path, "\\\x00") {
		return "", false
	}
	if u.Path == "" {
		return from, true
	}
	p := path.Join(path.Dir(from), u.Path)
	if strings.HasPrefix(u.Path, "/") {
		p = strings.TrimPrefix(u.Path, "/")
	}
	if !safePath(p) {
		return "", false
	}
	return p, true
}

func (a audit) media(format string, b []byte, where string, depth int) {
	if !a.budget(b, where, depth) {
		return
	}
	switch format {
	case ".png":
		a.png(b, where, depth+1)
	case ".jpg", ".jpeg":
		a.jpeg(b, where, depth+1)
	default:
		// Format-specific frame, stream and metadata coverage is still
		// unavailable. Inspect printable runs for evidence independently.
		for i, s := range bytes.FieldsFunc(b, func(r rune) bool { return r < 32 || r > 126 }) {
			if len(s) >= 6 {
				a.text(s, fmt.Sprintf("%s/metadata:%d", where, i+1), depth+1)
			}
		}
	}
}

func (a audit) png(b []byte, where string, depth int) {
	if !bytes.HasPrefix(b, pngMagic) {
		a.gap("decode", where, "PNG signature is invalid")
		return
	}
	b = b[len(pngMagic):]
	for i := 1; len(b) >= 12; i++ {
		if i > maxItems {
			a.gap("decoding-limit", where, "PNG metadata chunk limit reached")
			return
		}
		loc := fmt.Sprintf("%s/chunk:%d", where, i)
		n := int(binary.BigEndian.Uint32(b))
		if n > len(b)-12 || crc32.ChecksumIEEE(b[4:8+n]) != binary.BigEndian.Uint32(b[8+n:]) {
			break
		}
		kind, data := string(b[4:8]), b[8:8+n]
		b = b[12+n:]
		switch kind {
		case "tEXt", "zTXt", "iTXt":
			a.pngText(data, kind, loc, depth+1)
		case "eXIf":
			for _, field := range bytes.Split(data, []byte{0}) {
				if printable(field) {
					a.text(field, loc, depth+1)
				}
			}
		case "IEND":
			if len(b) == 0 && n == 0 {
				return
			}
		}
	}
	a.gap("decode", where, "PNG chunks are invalid or incomplete")
}

func latin1(data []byte) []byte {
	runes := make([]rune, len(data))
	for i, b := range data {
		runes[i] = rune(b)
	}
	return []byte(string(runes))
}

func (a audit) pngText(b []byte, kind, where string, depth int) {
	key, b, ok := bytes.Cut(b, []byte{0})
	if !ok || len(key) == 0 {
		a.gap("decode", where, "PNG text metadata is malformed")
		return
	}
	a.text(latin1(key), where+"/keyword", depth)
	if kind == "tEXt" {
		a.text(latin1(b), where+"/text", depth)
		return
	}
	compressed := kind == "zTXt"
	if kind == "iTXt" && len(b) >= 2 && b[0] <= 1 && b[1] == 0 {
		compressed = b[0] == 1
		language, rest, ok := bytes.Cut(b[2:], []byte{0})
		translated, content, ok2 := bytes.Cut(rest, []byte{0})
		if !ok || !ok2 {
			a.gap("decode", where, "PNG international text metadata is malformed")
			return
		}
		a.text(language, where+"/language", depth)
		a.text(translated, where+"/translated-keyword", depth)
		b = content
	} else if kind == "zTXt" && len(b) > 1 && b[0] == 0 {
		b = b[1:]
	} else {
		a.gap("decode", where, "PNG text compression is unsupported")
		return
	}
	if compressed {
		source := bytes.NewReader(b)
		r, err := zlib.NewReader(source)
		if err != nil {
			a.gap("decode", where, "PNG text decompression failed")
			return
		}
		defer r.Close()
		b, err = readBounded(r, min(maxFile, a.remaining))
		if err != nil || source.Len() != 0 {
			a.gap("decode", where, "PNG text decompression failed")
			return
		}
	}
	if kind == "zTXt" {
		b = latin1(b)
	}
	a.text(b, where+"/text", depth)
}

func (a audit) jpeg(b []byte, where string, depth int) {
	if len(b) >= 2 && b[0] == 0xff && b[1] == 0xd8 {
		b = b[2:]
		for i := 1; len(b) >= 4 && b[0] == 0xff; i++ {
			marker := b[1]
			if marker == 0xff {
				b = b[1:]
				continue
			}
			if marker == 0xda || marker == 0xd9 {
				return
			}
			n := int(binary.BigEndian.Uint16(b[2:]))
			if n < 2 || n > len(b)-2 {
				break
			}
			if marker == 0xfe || marker >= 0xe0 && marker <= 0xef {
				for _, field := range bytes.FieldsFunc(b[4:2+n], func(r rune) bool { return r < 32 || r > 126 }) {
					a.text(field, fmt.Sprintf("%s/segment:%d", where, i), depth+1)
				}
			}
			b = b[2+n:]
		}
	}
	a.gap("decode", where, "JPEG metadata segments are invalid")
}
