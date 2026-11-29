package scrub

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
)

var synthetic = Dictionary{
	Infrastructure: []string{"internal-build.example.invalid"},
	Identity:       []string{"Synthetic Research Cooperative"},
	Restricted:     []string{"clearing-control-literal"},
}

func TestFourClassesInEachSurface(t *testing.T) {
	for _, tt := range []struct{ class, seed, pathSeed string }{
		{infrastructure, synthetic.Infrastructure[0], synthetic.Infrastructure[0]},
		{identity, synthetic.Identity[0], synthetic.Identity[0]},
		{credential, "sk-proj-TestOnly_0123456789abcdef", "sk-proj-TestOnly_0123456789abcdef"},
		{clearance, synthetic.Restricted[0], synthetic.Restricted[0]},
	} {
		t.Run(tt.class, func(t *testing.T) {
			seed, _ := json.Marshal(tt.seed)
			var escaped strings.Builder
			for _, r := range tt.seed {
				fmt.Fprintf(&escaped, "&#%d;", r)
			}
			for _, surface := range []struct {
				name, file string
				b          []byte
				exit       int
			}{
				{"json", "result-test.json", []byte(`{"note":` + string(seed) + `}`), 1},
				{"path", tt.pathSeed + ".txt", []byte("text fixture"), 1},
				{"anonymized-session-metadata", "session.jsonl", []byte(`{"type":"session","id":"synthetic","cwd":"/home/seg1/seg2"}` + "\n" + `{"type":"model_change","modelId":` + string(seed) + `}` + "\n"), 1},
				{"encoded-html", "replay.html", []byte("<html><body>" + escaped.String() + "</body></html>"), 1},
				{"image-metadata", "capture.png", makePNG(t, tt.seed), 2},
			} {
				t.Run(surface.name, func(t *testing.T) {
					report := scanControl(surface.file, surface.b, surface.name == "anonymized-session-metadata")
					if report.Exit != surface.exit {
						t.Fatalf("scanner exit = %d; want %d", report.Exit, surface.exit)
					}
					found := false
					for _, f := range report.Findings {
						if f.Class == tt.class && f.Rule != "media-unavailable" {
							found = true
						}
					}
					if !found {
						t.Fatalf("scanner did not record seeded class %s", tt.class)
					}
					encoded, _ := json.Marshal(report)
					if bytes.Contains(encoded, []byte(tt.seed)) {
						t.Fatal("private report copied the matching value")
					}
				})
			}
		})
	}
}

func scanControl(name string, data []byte, mocks bool) *Report {
	r := &Report{}
	s := scanner{dict: synthetic, report: r, remaining: maxScan}
	a := audit{scanner: &s, sum: digest(data), seen: map[string]bool{}, mockPaths: mocks}
	a.text([]byte(name), "path", 0)
	a.content(name, data, "body", 0, false, false)
	return r
}

func makePNG(t *testing.T, value string) []byte {
	t.Helper()
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	body := []byte("Comment\x00" + value)
	var chunk bytes.Buffer
	binary.Write(&chunk, binary.BigEndian, uint32(len(body)))
	chunk.WriteString("tEXt")
	chunk.Write(body)
	binary.Write(&chunk, binary.BigEndian, crc32.ChecksumIEEE(chunk.Bytes()[4:]))
	b := imageBytes.Bytes()
	return bytes.Join([][]byte{b[:len(b)-12], chunk.Bytes(), b[len(b)-12:]}, nil)
}

func TestDecodingAndPolicyErrors(t *testing.T) {
	seed := synthetic.Identity[0]
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	tarball := tar.NewWriter(compressed)
	if err := tarball.WriteHeader(&tar.Header{Name: "note.txt", Mode: 0o600, Size: int64(len(seed))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarball.Write([]byte(seed)); err != nil {
		t.Fatal(err)
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		data []byte
		exit int
	}{
		{"clean.json", []byte(`{"text":"An example document","url":"https://example.org"}`), 0},
		{"url.txt", []byte("%53ynthetic%20Research%20Cooperative"), 1},
		{"address.txt", []byte("http://[fd12::1234]:1234/"), 1},
		{"address-mapped.txt", []byte("https://[::ffff:100.64.0.1]/"), 1},
		{"pane.txt", []byte("run in panel %42"), 1},
		{"archive.tar.gz", archive.Bytes(), 1},
		{"embedded.txt", []byte("data:text/plain;base64," + base64.StdEncoding.EncodeToString([]byte(seed))), 1},
		{"embedded-still.json", []byte(`{"blob":"` + base64.StdEncoding.EncodeToString(makePNG(t, seed)) + `"}`), 2},
		{"invalid.png", []byte("synthetic bytes, not valid PNG"), 2},
		{"invalid.zip", []byte(seed), 2},
		{"invalid.html", []byte("<p>data:text/plain;base64,%%%</p>"), 2},
		{"invalid.json", []byte(`{"note":"Synthetic Research Cooperative","note":"also duplicate"}`), 2},
		{"unknown.dat", []byte(seed), 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := scanControl(test.name, test.data, false).Exit; got != test.exit {
				t.Fatalf("exit %d, want %d", got, test.exit)
			}
		})
	}
}

func TestZIPMembersAndUnindexedBytes(t *testing.T) {
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	f, err := archive.Create("notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(synthetic.Identity[0])); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if r := scanControl("notes.zip", b.Bytes(), false); r.Exit != 1 || !hasRule(r, "local-identity") {
		t.Fatal("ZIP archive member was not inspected")
	}
	appended := append(bytes.Clone(b.Bytes()), []byte("ignored trailer")...)
	if r := scanControl("notes.zip", appended, false); r.Exit != 2 || !hasRule(r, "decode") {
		t.Fatal("unindexed ZIP trailer did not fail closed")
	}
}
