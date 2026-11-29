package gate

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
)

const testAssertionRule = "node-tap-v8/1"

type TestAssertionEvidence struct {
	Area   string `json:"area"`
	Test   string `json:"test"`
	Source string `json:"source"`
	SHA256 string `json:"source_sha256"`
	Calls  int    `json:"covered_assertion_calls"`
}

type testSource struct {
	path, text, digest string
}

var (
	directTestFile = regexp.MustCompile(`^[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*\.(?:mjs|cjs|js)$`)
	testBlock      = regexp.MustCompile("(?ms)^[ \\t]*test\\([\x22']([^\x22'\\r\\n]+)[\x22'],[ \\t]*(?:async[ \\t]+)?\\(\\)[ \\t]*=>[ \\t]*\\{(.*?)^\\}\\);[ \\t]*$")
	assertionCall  = regexp.MustCompile(`(?m)^[ \t]*assert\.(?:equal|strictEqual|deepEqual|deepStrictEqual|notEqual|notStrictEqual|ok|throws|rejects|match)\(\s*[A-Za-z_$][\w.$]*`)
	tapOK          = regexp.MustCompile(`(?m)^ok [1-9][0-9]* - ([^\r\n#]+)\r?$`)
	testAreas      = []struct {
		id    string
		terms []*regexp.Regexp
	}{
		{"bradley-terry-intervals", testTerms(`bradley[\s_–—-]*terry|\bbt\b`, `interval|confidence|sandwich|ci95`)},
		{"pareto", testTerms(`pareto|frontier|dominance`)},
		{"distributions", testTerms(`distribution|histogram|bootstrap`)},
		{"score-aggregation", testTerms(`aggregat|harmonic|\boverall\b|composite`)},
	}
)

func testTerms(terms ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(terms))
	for _, term := range terms {
		out = append(out, regexp.MustCompile("(?i)"+term))
	}
	return out
}

func directTestSources(cmd, work string) []testSource {
	args := strings.Fields(cmd)
	if len(args) < 3 || args[0] != "node" || args[1] != "--test" {
		return nil
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		return nil
	}
	defer root.Close()
	seen := map[string]bool{}
	var sources []testSource
	for _, path := range args[2:] {
		path = strings.TrimPrefix(path, "./")
		if !filepath.IsLocal(path) || filepath.Clean(path) != path || !directTestFile.MatchString(path) || seen[path] {
			return nil
		}
		seen[path] = true
		info, err := root.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<10 {
			return nil
		}
		data, err := root.ReadFile(path)
		if err != nil || len(data) > 256<<10 {
			return nil
		}
		sources = append(sources, testSource{path, string(data), fmt.Sprintf("sha256:%x", sha256.Sum256(data))})
	}
	return sources
}

type coverageRange struct {
	Start int `json:"startOffset"`
	End   int `json:"endOffset"`
	Count int `json:"count"`
}

func nodeCoverage(work, dir string) map[string][][]coverageRange {
	root, err := os.OpenRoot(work)
	if err != nil {
		return nil
	}
	defer root.Close()
	paths, err := fs.Glob(root.FS(), filepath.Join(dir, "coverage-*.json"))
	if err != nil || len(paths) > 128 {
		return nil
	}
	out := map[string][][]coverageRange{}
	for _, file := range paths {
		info, err := root.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
			return nil
		}
		raw, err := root.ReadFile(file)
		var report struct {
			Result []struct {
				URL       string
				Functions []struct{ Ranges []coverageRange }
			}
		}
		if err != nil || len(raw) > 32<<20 || json.Unmarshal(raw, &report) != nil {
			return nil
		}
		for _, script := range report.Result {
			if path, local := strings.CutPrefix(script.URL, "file:///work/"); local {
				for _, fn := range script.Functions {
					out[path] = append(out[path], fn.Ranges)
				}
			}
		}
	}
	return out
}

// A covered assertion must be inside the executed callback. The most
// specific V8 range takes precedence over its enclosing function.
func assertionCovered(offset, start, end int, functions [][]coverageRange) bool {
	for _, fn := range functions {
		if len(fn) == 0 || fn[0].Start < start || fn[0].End > end {
			continue
		}
		var best coverageRange
		for _, r := range fn {
			if r.Start <= offset && offset < r.End && (best.End == 0 || r.End-r.Start < best.End-best.Start) {
				best = r
			}
		}
		if best.Count > 0 {
			return true
		}
	}
	return false
}

func coveredTestAreas(output string, sources []testSource, coverage map[string][][]coverageRange) []TestAssertionEvidence {
	executed := map[string]int{}
	for _, match := range tapOK.FindAllStringSubmatch(output, -1) {
		executed[match[1]]++
	}
	n := len(executed)
	if n == 0 || !strings.Contains(output, fmt.Sprintf("\n# tests %d\n# suites 0\n# pass %d\n# fail 0\n", n, n)) ||
		!strings.Contains(output, "\n# skipped 0\n# todo 0\n") {
		return nil
	}
	titles := map[string]int{}
	for _, src := range sources {
		for _, m := range testBlock.FindAllStringSubmatch(src.text, -1) {
			titles[m[1]]++
		}
	}
	var evidence []TestAssertionEvidence
	for _, src := range sources {
		if !strings.Contains(src.text, "node:test") || !strings.Contains(src.text, "node:assert") {
			continue
		}
		offset := func(index int) int { return len(utf16.Encode([]rune(src.text[:index]))) }
		for _, m := range testBlock.FindAllStringSubmatchIndex(src.text, -1) {
			title, body := src.text[m[2]:m[3]], src.text[m[4]:m[5]]
			if executed[title] != 1 || titles[title] != 1 {
				continue
			}
			calls := 0
			for _, a := range assertionCall.FindAllStringIndex(body, -1) {
				call := m[4] + a[0] + len(body[a[0]:a[1]]) - len(strings.TrimLeft(body[a[0]:a[1]], " \t"))
				if assertionCovered(offset(call), offset(m[3]), offset(m[1]), coverage[src.path]) {
					calls++
				}
			}
			if calls == 0 {
				continue
			}
			for _, area := range testAreas {
				if !slices.ContainsFunc(area.terms, func(term *regexp.Regexp) bool { return !term.MatchString(title + " " + body) }) {
					evidence = append(evidence, TestAssertionEvidence{area.id, title, src.path, src.digest, calls})
				}
			}
		}
	}
	return evidence
}
