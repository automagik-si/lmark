package blind

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/scrub"
	"github.com/klauspost/compress/zstd"
)

const (
	maxArchive        = 128 << 20
	maxUnpacked       = 256 << 20
	maxSourceFile     = 1 << 20
	maxArchiveEntries = 25000
	maxInventoryFiles = 2048
)

type manifest struct {
	Install string `json:"install"`
	Build   string `json:"build"`
	Test    string `json:"test"`
	Serve   string `json:"serve"`
	Port    int    `json:"port"`
	Entry   string `json:"entry"`
}

func (p Packager) project(ctx context.Context, run *frozenRun, dictionary scrub.Dictionary, required []string) (sideText, inventory, []scrub.TextAsset, error) {
	view := sideText{Source: []sourceFile{}}
	inv := inventory{Version: Version, View: View, Transformation: Transformation, Source: run.pin,
		Lines: map[string]lineMap{}, Observations: map[string]string{}, Files: []inventoryEntry{},
		Omissions: []omission{{Reason: mediaReason}}}
	mandatory := map[string]bool{}
	for _, name := range required {
		if !sourcePath(name) || mandatory[name] {
			return view, inv, nil, errors.New("invalid or duplicate required source path")
		}
		mandatory[name] = true
	}
	archive, err := scrub.ReadPinned(run.Root, run.pin.Source, run.pin.Archive, maxArchive)
	if err != nil {
		return view, inv, nil, errors.New("sealed workspace archive is unavailable or exceeds the size limit")
	}
	decoder, err := zstd.NewReader(bytes.NewReader(archive), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxArchive))
	if err != nil {
		return view, inv, nil, errors.New("sealed workspace compression is unsupported")
	}
	defer decoder.Close()
	var assets []scrub.TextAsset
	paths := map[string]bool{}
	blinded := map[string]bool{}
	var outputBytes int
	hidden := make(map[string]bool, len(p.HiddenDigests))
	for _, pin := range p.HiddenDigests {
		hidden[pin] = true
	}
	starterDigests := make(map[string]bool, len(run.starter))
	for _, pin := range run.starter {
		delete(hidden, pin)
		starterDigests[pin] = true
	}
	limited := &io.LimitedReader{R: decoder, N: maxUnpacked + 1}
	tree := tar.NewReader(limited)
	for count := 0; ; count++ {
		if err := ctx.Err(); err != nil {
			return view, inv, nil, err
		}
		header, err := tree.Next()
		if err == io.EOF && limited.N > 0 {
			break
		}
		if err != nil || limited.N <= 0 || count >= maxArchiveEntries {
			return view, inv, nil, errors.New("sealed workspace archive is unreadable or exceeds traversal limits")
		}
		name := strings.TrimPrefix(header.Name, "./")
		if header.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
			if name == "." || name == "" {
				continue
			}
		}
		if !sourcePath(name) || paths[name] {
			return view, inv, nil, errors.New("sealed workspace has ambiguous or unconfined paths")
		}
		paths[name] = true
		if header.Typeflag == tar.TypeDir {
			continue
		}
		omit := func(reason, digest string) {
			inv.Omissions = append(inv.Omissions, omission{name, digest, reason})
		}
		if hiddenPath(name) {
			return view, inv, nil, errors.New("sealed workspace includes a hidden fixture path")
		}
		if why := excluded(name); why != "" {
			omit(why, "")
			continue
		}
		if header.Typeflag != tar.TypeReg {
			omit("links and special files are withheld", "")
			continue
		}
		if name != "lmark.json" && !supportedText(name) {
			omit("unsupported file format withheld", "")
			continue
		}
		if header.Size > maxSourceFile {
			return view, inv, nil, errors.New("supported source file exceeds the size limit")
		}
		raw, err := io.ReadAll(tree)
		if err != nil || limited.N <= 0 {
			return view, inv, nil, errors.New("sealed workspace file cannot be read")
		}
		pin := probe.Digest(raw)
		if hidden[pin] {
			return view, inv, nil, errors.New("sealed workspace includes a file from the private fixture set")
		}
		if scrub.WithheldMedia(name, raw) {
			omit(mediaReason, pin)
			continue
		}
		if strings.HasPrefix(name, "fixtures/") && run.starter[name] != pin {
			return view, inv, nil, errors.New("fixture contents differ from the pinned public starter")
		}
		if name == "lmark.json" {
			cfg, _, err := app.ParseConfig(raw)
			if err != nil {
				return view, inv, nil, errors.New("sealed task manifest cannot be projected")
			}
			clean := func(s string) string { masked, _ := maskText(s, dictionary); return masked }
			view.Manifest = &manifest{clean(cfg.Install), clean(cfg.Build), clean(cfg.Test), clean(cfg.Serve), cfg.Port, clean(cfg.Entry)}
			if mandatory[name] && !same(view.Manifest, manifest{cfg.Install, cfg.Build, cfg.Test, cfg.Serve, cfg.Port, cfg.Entry}) {
				return view, inv, nil, errors.New("redaction removed required manifest evidence")
			}
			delete(mandatory, name)
			inv.addJSON("lmark.json", "manifest", view.Manifest)
			omit("only allowlisted task manifest fields are included", pin)
			continue
		}
		if run.starter[name] == pin && !mandatory[name] && !isLicense(name) {
			omit("unchanged public starter material", pin)
			continue
		}
		if !plainText(raw) {
			omit("unsupported binary or control characters withheld", pin)
			continue
		}
		visible := name
		if dictionary.IdentityText(visible) {
			handle, err := newHandle(dictionary)
			if err != nil {
				return view, inv, nil, err
			}
			visible = "source-" + handle + path.Ext(name)
			omit("identifying path renamed", pin)
		}
		body, masked := maskText(string(raw), dictionary)
		if isLicense(name) && (len(masked) > 0 || visible != name) {
			omit("licence attribution would be altered", pin)
			continue
		}
		if mandatory[name] && len(masked) > 0 {
			return view, inv, nil, errors.New("redaction removed required source evidence")
		}
		if blinded[visible] {
			return view, inv, nil, errors.New("blinded path collides with another source path")
		}
		blinded[visible] = true
		delete(mandatory, name)
		lines := splitLines(body)
		entry := sourceFile{Path: visible, Lines: make([]numberedLine, 0, len(lines))}
		for i, line := range lines {
			entry.Lines = append(entry.Lines, numberedLine{i + 1, line})
		}
		encoded, err := json.Marshal(entry)
		outputBytes += len(encoded)
		if err != nil || outputBytes > maxSide || len(assets) >= maxInventoryFiles {
			return view, inv, nil, errors.New("judge side exceeds its text limit")
		}
		view.Source = append(view.Source, entry)
		inv.Lines[visible] = lineMap{name, pin, len(lines), masked, starterDigests[pin]}
		inv.add("tree/"+visible, "source", []byte(body))
		assets = append(assets, scrub.TextAsset{Path: visible, Data: []byte(body)})
	}
	if err := drainTarPadding(limited); err != nil || limited.N <= 0 {
		return view, inv, nil, errors.New("archive has unsupported data following its workspace")
	}
	if len(mandatory) != 0 {
		return view, inv, nil, errors.New("required comparison evidence was withheld")
	}
	if view.Manifest == nil {
		view.ManifestMissing = "sealed task manifest unavailable"
	}
	view.Result, err = p.execution(run, &inv)
	if err != nil {
		return view, inv, nil, err
	}
	inv.addJSON("result.json", "result", view.Result)
	slices.SortFunc(inv.Files, func(a, b inventoryEntry) int { return strings.Compare(a.Path, b.Path) })
	slices.SortFunc(view.Source, func(a, b sourceFile) int { return strings.Compare(a.Path, b.Path) })
	return view, inv, assets, nil
}

func drainTarPadding(r io.Reader) error {
	var buf [16 << 10]byte
	for {
		n, err := r.Read(buf[:])
		if bytes.IndexFunc(buf[:n], func(c rune) bool { return c != 0 }) >= 0 {
			return errors.New("nonzero data after tar")
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (inv *inventory) add(name, kind string, body []byte) {
	inv.Files = append(inv.Files, inventoryEntry{scrub.Entry{Path: name, Size: int64(len(body)), Digest: probe.Digest(body)}, kind})
}

func (inv *inventory) addJSON(name, kind string, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("invalid typed %s projection", kind))
	}
	inv.add(name, kind, raw)
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var lines []string
	for s != "" {
		line, tail, found := strings.Cut(s, "\n")
		if found {
			line += "\n"
		}
		lines = append(lines, line)
		s = tail
	}
	return lines
}

func maskText(s string, dictionary scrub.Dictionary) (string, []int) {
	var masked []int
	var out strings.Builder
	for i, line := range splitLines(s) {
		if dictionary.IdentityText(line) {
			masked = append(masked, i+1)
			out.WriteString("[redacted]")
			switch {
			case strings.HasSuffix(line, "\r\n"):
				out.WriteString("\r\n")
			case strings.HasSuffix(line, "\n"):
				out.WriteByte('\n')
			}
		} else {
			out.WriteString(line)
		}
	}
	return out.String(), masked
}

func sourcePath(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "../") &&
		path.Clean(name) == name && !strings.ContainsRune(name, '\\') && utf8.ValidString(name) &&
		strings.IndexFunc(name, unicode.IsControl) < 0 && len(name) <= 512
}

func hiddenPath(name string) bool {
	for part := range strings.SplitSeq(strings.ToLower(name), "/") {
		switch part {
		case "hidden-fixtures", "hidden_fixtures", "private-fixtures", "hidden", ".hidden":
			return true
		}
	}
	return false
}

func excluded(name string) string {
	for part := range strings.SplitSeq(strings.ToLower(name), "/") {
		switch part {
		case ".git", ".hg", ".svn", ".claude", ".codex", ".agents", ".omp", ".herdr", ".lmark", ".github",
			"node_modules", "vendor", ".cache", ".next", ".pnpm-store", ".npm", "__pycache__", ".venv",
			"artifacts", "shadow", "shadows", "snapshots", "transcripts", "sessions", "profiles", "harness",
			".gitignore", ".gitattributes", ".gitmodules", ".npmrc", ".netrc", ".env", "agents.md", "claude.md":
			return "private metadata, dependency tree or harness material withheld"
		case "brand":
			return "brand copy withheld from the private judge text view"
		}
		if strings.HasPrefix(part, ".env.") || strings.HasSuffix(part, ".log") {
			return "local config or transcript withheld"
		}
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".vtt", ".srt":
		return mediaReason
	}
	if scrub.WithheldMedia(name, nil) {
		return mediaReason
	}
	return ""
}

func isLicense(name string) bool {
	base := strings.ToLower(path.Base(name))
	return strings.HasPrefix(base, "license") || strings.HasPrefix(base, "licence") || strings.HasPrefix(base, "copying") ||
		strings.HasPrefix(base, "notice") || strings.HasPrefix(base, "ofl-")
}

func supportedText(name string) bool {
	if isLicense(name) {
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm", ".css", ".scss", ".js", ".mjs", ".cjs", ".ts", ".tsx", ".jsx", ".vue", ".svelte", ".astro",
		".txt", ".md", ".markdown", ".rst", ".adoc", ".json", ".jsonl", ".map", ".yaml", ".yml", ".toml", ".lock", ".xml",
		".csv", ".tsv", ".sh", ".go", ".rs", ".py", ".rb", ".java", ".sql", ".c", ".h", ".cpp", ".hpp", ".wasm.txt":
		return true
	}
	switch strings.ToLower(path.Base(name)) {
	case "readme", "makefile", "dockerfile":
		return true
	}
	return false
}

func plainText(data []byte) bool {
	return utf8.Valid(data) && strings.IndexFunc(string(data), func(r rune) bool {
		return !unicode.IsPrint(r) && r != '\n' && r != '\r' && r != '\t'
	}) < 0
}
