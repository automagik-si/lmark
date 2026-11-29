package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

func modelPath(path string) bool {
	path, _, _ = strings.Cut(path, "?")
	switch path {
	case "/v1/chat/completions", "/v1/completions":
		return true
	default:
		return false
	}
}

var modelIdentity = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,255}$`)

func modelEnvelope(data []byte) string {
	var response struct {
		Model   string            `json:"model"`
		Object  string            `json:"object"`
		Choices []json.RawMessage `json:"choices"`
	}
	if json.Unmarshal(data, &response) != nil || !modelIdentity.MatchString(response.Model) || response.Choices == nil {
		return ""
	}
	switch response.Object {
	case "chat.completion", "chat.completion.chunk", "text_completion":
		return response.Model
	}
	return ""
}

// answeringModel accepts protocol metadata from a complete JSON envelope or
// complete SSE frame. Text generated inside choices is never attribution.
func answeringModel(head []byte, size int64) string {
	if size == int64(len(head)) {
		if model := modelEnvelope(head); model != "" {
			return model
		}
	}
	for len(head) > 0 {
		frame, rest, ok := bytes.Cut(head, []byte("\n\n"))
		if !ok {
			frame, rest, ok = bytes.Cut(head, []byte("\r\n\r\n"))
		}
		if !ok {
			break
		}
		head = rest
		if data, ok := bytes.CutPrefix(frame, []byte("data:")); ok {
			if model := modelEnvelope(bytes.TrimSpace(data)); model != "" {
				return model
			}
		}
	}
	return ""
}
