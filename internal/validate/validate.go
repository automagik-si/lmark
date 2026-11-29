// Package validate is `lmark validate <run-dir>` (RFC-0002 section 8). A record passes only when all six checks pass:
//
//  1. measurements.json validates against schemas/measurements-1.schema.json;
//  2. every manifest entry exists with a matching sha256 and byte count, and manifest_sha256 matches manifest.json;
//  3. system_key, config_key and time_key recompute to the stored values;
//  4. every null has a missing entry (the entry names the null's path or one of its parents);
//  5. bubblewrap records carry official: false and the label "jailed, unofficial";
//  6. a run with official: true has prompt.match true and environment.isolation "sandbox".
package validate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"automagik.si/lmark/internal/keys"
	"automagik.si/lmark/schemas"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// JailLabel is the label every first-light bubblewrap record carries (decision 2).
const JailLabel = "jailed, unofficial"

// Check is the result of one of the six checks.
type Check struct {
	N        int      `json:"n"`
	Name     string   `json:"name"`
	OK       bool     `json:"ok"`
	Problems []string `json:"problems,omitempty"`
}

// Result is the result of all checks.
type Result []Check

// OK reports whether every check passed.
func (r Result) OK() bool {
	for _, c := range r {
		if !c.OK {
			return false
		}
	}
	return len(r) == 6
}

// String is the report `lmark validate` prints.
func (r Result) String() string {
	var b strings.Builder
	for _, c := range r {
		state := "ok"
		if !c.OK {
			state = "FAIL"
		}
		fmt.Fprintf(&b, "check %d %s: %s\n", c.N, c.Name, state)
		for _, p := range c.Problems {
			fmt.Fprintf(&b, "  - %s\n", p)
		}
	}
	return b.String()
}

var compiledSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemas.Measurements1))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("measurements-1.schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("measurements-1.schema.json")
})

// SchemaErrors validates a record (generic JSON value) against measurements/1.
func SchemaErrors(record any) []string {
	s, err := compiledSchema()
	if err != nil {
		return []string{"schema does not compile: " + err.Error()}
	}
	if err := s.Validate(record); err != nil {
		var out []string
		for _, line := range strings.Split(err.Error(), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "- at ") || strings.HasPrefix(line, "at ") {
				out = append(out, strings.TrimPrefix(line, "- "))
			}
		}
		if len(out) == 0 {
			out = append(out, err.Error())
		}
		if len(out) > 50 {
			out = append(out[:50], fmt.Sprintf("... %d more", len(out)-50))
		}
		return out
	}
	return nil
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	nb, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), nb, nil
}

// NullPaths lists the paths of every null in a generic JSON value, list items as [n].
func NullPaths(v any) []string {
	var out []string
	var walk func(p string, v any)
	walk = func(p string, v any) {
		switch x := v.(type) {
		case nil:
			out = append(out, p)
		case map[string]any:
			ks := make([]string, 0, len(x))
			for k := range x {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			for _, k := range ks {
				q := k
				if p != "" {
					q = p + "." + k
				}
				walk(q, x[k])
			}
		case []any:
			for i, e := range x {
				walk(p+"["+strconv.Itoa(i)+"]", e)
			}
		}
	}
	walk("", v)
	return out
}

var dotIndex = regexp.MustCompile(`\.(\d+)(\.|$)`)

// NormalizePath writes list indices as [n]: "a.b.3.c" and "a.b[3].c" both become "a.b[3].c".
func NormalizePath(p string) string {
	for {
		q := dotIndex.ReplaceAllString(p, "[$1]$2")
		if q == p {
			return p
		}
		p = q
	}
}

func parent(p string) string {
	i := strings.LastIndexAny(p, ".[")
	if i <= 0 {
		return ""
	}
	return p[:i]
}

// Covered reports whether a null at path p is covered by a missing entry for p or one of its parents.
func Covered(p string, fields map[string]bool) bool {
	for p != "" {
		if fields[p] {
			return true
		}
		p = parent(p)
	}
	return false
}

// MissingFields returns the normalized field paths of a record's missing entries.
func MissingFields(record map[string]any) map[string]bool {
	fields := map[string]bool{}
	if l, ok := record["missing"].([]any); ok {
		for _, e := range l {
			if m, ok := e.(map[string]any); ok {
				if f, ok := m["field"].(string); ok {
					fields[NormalizePath(f)] = true
				}
			}
		}
	}
	return fields
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Record runs checks 1, 3, 4, 5 and 6 on a record in memory; check 2 needs the run directory.
func Record(record any) Result {
	var res Result
	errs := SchemaErrors(record)
	res = append(res, Check{N: 1, Name: "schema", OK: len(errs) == 0, Problems: errs})
	rec, _ := record.(map[string]any)
	if rec == nil {
		rec = map[string]any{}
	}

	var probs []string
	if k, err := keys.Compute(rec); err != nil {
		probs = append(probs, "keys could not be computed: "+err.Error())
	} else {
		run := asMap(rec["run"])
		for _, c := range []struct{ name, want string }{{"system_key", k.System}, {"config_key", k.Config},
			{"time_key", k.Time}} {
			if run[c.name] != c.want {
				probs = append(probs, fmt.Sprintf("%s stored %v recomputes to %s", c.name, run[c.name], c.want))
			}
		}
	}
	res = append(res, Check{N: 3, Name: "keys", OK: len(probs) == 0, Problems: probs})

	probs = nil
	fields := MissingFields(rec)
	for _, p := range NullPaths(rec) {
		if !Covered(p, fields) {
			probs = append(probs, "null without a missing entry: "+p)
		}
	}
	if len(probs) > 50 {
		probs = append(probs[:50], fmt.Sprintf("... %d more", len(probs)-50))
	}
	res = append(res, Check{N: 4, Name: "null rule", OK: len(probs) == 0, Problems: probs})

	env := asMap(rec["environment"])
	run := asMap(rec["run"])
	probs = nil
	if env["isolation"] == "bubblewrap" {
		if env["official"] != false || run["official"] != false {
			probs = append(probs, "a bubblewrap record must carry official: false (run and environment)")
		}
		if env["label"] != JailLabel {
			probs = append(probs, fmt.Sprintf("a bubblewrap record must carry the label %q", JailLabel))
		}
	}
	res = append(res, Check{N: 5, Name: "first-light label", OK: len(probs) == 0, Problems: probs})

	probs = nil
	if run["official"] == true || env["official"] == true {
		if asMap(rec["prompt"])["match"] != true {
			probs = append(probs, "official run without prompt.match true")
		}
		if env["isolation"] != "sandbox" {
			probs = append(probs, "official run outside the disposable container sandbox")
		}
	}
	res = append(res, Check{N: 6, Name: "official rule", OK: len(probs) == 0, Problems: probs})
	return res
}

// Manifest is check 2 for one run directory.
func Manifest(dir string, record map[string]any) Check {
	var probs []string
	mpath := filepath.Join(dir, "manifest.json")
	data, err := os.ReadFile(mpath)
	if err != nil {
		return Check{N: 2, Name: "manifest", OK: false, Problems: []string{"manifest.json unreadable: " + err.Error()}}
	}
	sum := sha256.Sum256(data)
	if record["manifest_sha256"] != hex.EncodeToString(sum[:]) {
		probs = append(probs, "manifest_sha256 does not match manifest.json")
	}
	var m struct {
		Run   string `json:"run"`
		Files []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
			Bytes  *int64 `json:"bytes"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		probs = append(probs, "manifest.json unreadable: "+err.Error())
	}
	if m.Run != asMap(record["run"])["id"] {
		probs = append(probs, "manifest.run differs from run.id")
	}
	for _, f := range m.Files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if strings.Contains(f.Path, "..") || filepath.IsAbs(f.Path) {
			probs = append(probs, "manifest path leaves the run directory: "+f.Path)
			continue
		}
		got, nb, err := sha256File(p)
		if err != nil {
			probs = append(probs, "missing artifact "+f.Path)
			continue
		}
		if got != f.SHA256 {
			probs = append(probs, "sha256 mismatch "+f.Path)
		}
		if f.Bytes != nil && nb != *f.Bytes {
			probs = append(probs, "byte count mismatch "+f.Path)
		}
	}
	return Check{N: 2, Name: "manifest", OK: len(probs) == 0, Problems: probs}
}

// LockDir locks a run directory while the manifest and measurements pair is being read or published.
func LockDir(dir string, exclusive bool) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), mode); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Dir runs all six checks on a run directory.
func Dir(dir string) Result {
	lock, err := LockDir(dir, false)
	if err != nil {
		return Result{{N: 1, Name: "schema", Problems: []string{"run directory unavailable: " + err.Error()}}}
	}
	defer lock.Close()
	_, res := ReadLockedDir(dir)
	return res
}

// ReadLockedDir returns the measurements and all six checks. The caller holds a
// shared or exclusive LockDir for the measurement, manifest and artifact reads.
func ReadLockedDir(dir string) (map[string]any, Result) {
	data, err := os.ReadFile(filepath.Join(dir, "measurements.json"))
	if err != nil {
		return nil, Result{{N: 1, Name: "schema", OK: false, Problems: []string{"measurements.json unreadable: " + err.Error()}}}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var rec any
	if err := dec.Decode(&rec); err != nil {
		return nil, Result{{N: 1, Name: "schema", OK: false, Problems: []string{"measurements.json is not JSON: " + err.Error()}}}
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, Result{{N: 1, Name: "schema", OK: false, Problems: []string{"measurements.json has trailing content"}}}
	}
	res := Record(rec)
	m, _ := rec.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	out := Result{res[0], Manifest(dir, m)}
	return m, append(out, res[1:]...)
}
