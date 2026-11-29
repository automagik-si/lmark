package scrub

import (
	"encoding/base64"
	"testing"
)

func TestJudgeTextUsesPublicationDecoders(t *testing.T) {
	pin := digest([]byte("scanner"))
	dict := Dictionary{Identity: []string{"rehearsal identity"}, Restricted: []string{"hidden fixture sample"}}
	body := []byte(`{"sides":[{"text":"clean source"}]}`)
	clean := []TextAsset{{Path: "viewer.html", Data: []byte(`<!doctype html><script src="app.js"></script><p>Clean text</p>`)},
		{Path: "app.js", Data: []byte("export const system = 'Aurora';")}}
	if r := ScanJudgeText(dict, pin, body, clean); r.Exit != 0 {
		t.Fatalf("inert source blocked: %+v", r.Findings)
	}
	for _, tc := range []struct{ name, path, data string }{
		{"escaped JSON key", "a.json", `{"hidden\u0020fixture\u0020sample":true}`},
		{"HTML entity attribute", "viewer.html", `<meta content="rehearsal&#32;identity">`},
		{"encoded author", "main.js", `// co\u002dauthored-by: unseen name`},
		{"image attachment", "main.js", `export const image = '` + base64.StdEncoding.EncodeToString(append(pngMagic, 0, 0, 0, 0)) + `';`},
		{"image URL", "viewer.html", `<a href="https://example.test/cover%2Epng">detail</a>`},
		{"unsupported escaped CSS dependent link", "main.css", `body { background: url(cover\2e png); }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if result := ScanJudgeText(dict, pin, body, []TextAsset{{tc.path, []byte(tc.data)}}); result.Exit == 0 {
				t.Fatal("judge scanner unexpectedly cleared the unsafe source")
			}
		})
	}
	final := []byte(`{"sides":[{"text":"hidden\u0020fixture\u0020sample"}]}`)
	if r := ScanJudgeText(dict, pin, final, clean); r.Exit != 1 {
		t.Fatalf("exact request string was not checked: %+v", r.Findings)
	}
}
