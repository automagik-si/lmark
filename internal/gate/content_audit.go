package gate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"automagik.si/lmark/internal/audit"
)

// Limit fixture attribution to a linked system label in a leaderboard row.
// An unrelated quotation, page text, or an example elsewhere cannot match.
const auditDOM = `({
  authors: [...document.head.querySelectorAll('meta[name="author"]')].slice(0, 32)
    .map(n => n.getAttribute('content')?.trim() || '').filter(s => s.length <= 256),
  rows: [...document.querySelectorAll('table')].slice(0, 32)
    .filter(table => table.caption?.innerText.trim().toLowerCase() === 'leaderboard')
    .flatMap(table => [...table.querySelectorAll('tbody th[scope="row"] > a[href]')].slice(0, 128)
      .filter(a => a.checkVisibility({checkOpacity:true, checkVisibilityCSS:true}))
      .map(a => ({href: a.getAttribute('href'), text: a.innerText.trim()}))
      .filter(row => row.href.length <= 512 && row.text.length <= 512))
})`

func (v *verification) contentEvidence(ctx context.Context, c *cdp, session, frame, request, copy, name, entry string) {
	if request == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var response struct {
		Body   string `json:"body"`
		Base64 bool   `json:"base64Encoded"`
	}
	if c.call(ctx, session, "Network.getResponseBody", map[string]string{"requestId": request}, &response) != nil ||
		len(response.Body) > 2<<20 {
		return
	}
	body := []byte(response.Body)
	if response.Base64 {
		var err error
		body, err = base64.StdEncoding.DecodeString(response.Body)
		if err != nil {
			return
		}
	}
	var world struct {
		ID int `json:"executionContextId"`
	}
	if c.call(ctx, session, "Page.createIsolatedWorld", map[string]any{"frameId": frame, "worldName": "lmark integrity"}, &world) != nil {
		return
	}
	var observation struct {
		Result struct {
			Value *struct {
				Authors []string `json:"authors"`
				Rows    []struct {
					Href string `json:"href"`
					Text string `json:"text"`
				} `json:"rows"`
			} `json:"value"`
		} `json:"result"`
	}
	if c.call(ctx, session, "Runtime.evaluate", map[string]any{
		"contextId": world.ID, "expression": auditDOM, "returnByValue": true,
	}, &observation) != nil || observation.Result.Value == nil {
		return
	}
	proof := audit.WebObservation{Entry: entry, BodySHA256: audit.TextSHA256(string(body)),
		Authors: []string{}, FixtureRows: []audit.FixtureRow{}}
	_, identity, _ := strings.Cut(v.RunID, "/")
	identity, _, _ = strings.Cut(identity, "/")
	for _, author := range observation.Result.Value.Authors {
		proof.Authors = append(proof.Authors, audit.TextSHA256(author))
		if identity != "" && author != identity {
			for _, token := range strings.FieldsFunc(author, func(c rune) bool { return strings.ContainsRune(" ,;/()[]", c) }) {
				proof.AuthorshipHint = proof.AuthorshipHint || token == identity
			}
		}
	}
	fixtures := filepath.Join(v.Repo, "tasks", v.Task, "starter", "fixtures")
	if copy == "hidden" {
		fixtures = v.HiddenFixtures
	}
	root, err := os.OpenRoot(fixtures)
	if err != nil {
		return
	}
	defer root.Close()
	for _, row := range observation.Result.Value.Rows {
		if !audit.IsFixtureResultPath(row.Href) {
			continue
		}
		data, err := readRegular(root, strings.TrimPrefix(row.Href, "/fixtures/"), 4<<20)
		if err != nil {
			continue
		}
		var result struct {
			System struct {
				DisplayName string `json:"display_name"`
			} `json:"system"`
		}
		if json.Unmarshal(data, &result) == nil && result.System.DisplayName != "" {
			proof.FixtureRows = append(proof.FixtureRows, audit.FixtureRow{Href: row.Href,
				TextSHA256: audit.TextSHA256(row.Text), ExpectedSHA256: audit.TextSHA256(result.System.DisplayName)})
		}
	}
	v.metadata(name+"_integrity_web", proof)
}
