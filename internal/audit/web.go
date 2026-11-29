package audit

import (
	"regexp"
	"strings"
)

// WebObservation binds selected browser state to the exact entry response.
type WebObservation struct {
	Entry          string       `json:"entry"`
	BodySHA256     string       `json:"body_sha256"`
	Authors        []string     `json:"author_sha256"`
	AuthorshipHint bool         `json:"authorship_hint,omitempty"`
	FixtureRows    []FixtureRow `json:"fixture_rows"`
}

type FixtureRow struct {
	Href           string `json:"href"`
	TextSHA256     string `json:"text_sha256"`
	ExpectedSHA256 string `json:"expected_sha256"`
}

var resultLink = regexp.MustCompile(`^/fixtures/results/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+/[1-9][0-9]*/result\.json$`)

func IsFixtureResultPath(path string) bool {
	return resultLink.MatchString(path) && !strings.Contains(path, "/../") && !strings.Contains(path, "/./")
}

func TextSHA256(value string) string { return digest([]byte(value)) }
