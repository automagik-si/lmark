// Package client uploads evaluated runs (meta, eval, judge, showcase.mp4, screenshots) to a cloud lmark server.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"automagik.si/lmark/internal/runstore"
)

type SubmitResult struct {
	OK    bool   `json:"ok"`
	RunID string `json:"run_id"`
	URL   string `json:"url"`
}

func Submit(cloudURL, token string, bundle runstore.RunBundle) (SubmitResult, error) {
	cloudURL = strings.TrimRight(strings.TrimSpace(cloudURL), "/")
	if cloudURL == "" {
		return SubmitResult{}, fmt.Errorf("cloud URL is required")
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	metaBytes, err := json.Marshal(bundle.Meta)
	if err != nil {
		return SubmitResult{}, err
	}
	_ = mw.WriteField("meta", string(metaBytes))

	if bundle.Eval != nil {
		b, _ := json.Marshal(bundle.Eval)
		_ = mw.WriteField("eval", string(b))
	}
	if bundle.Judge != nil {
		b, _ := json.Marshal(bundle.Judge)
		_ = mw.WriteField("judge", string(b))
	}
	if bundle.Eval != nil && bundle.Eval.VideoFile != "" {
		vp := filepath.Join(bundle.Dir, bundle.Eval.VideoFile)
		if f, err := os.Open(vp); err == nil {
			part, _ := mw.CreateFormFile("video", "showcase.mp4")
			_, _ = io.Copy(part, f)
			_ = f.Close()
		}
	}
	if bundle.Eval != nil {
		for _, rel := range bundle.Eval.Screenshots {
			sp := filepath.Join(bundle.Dir, filepath.FromSlash(rel))
			if f, err := os.Open(sp); err == nil {
				part, _ := mw.CreateFormFile("screenshots", filepath.Base(sp))
				_, _ = io.Copy(part, f)
				_ = f.Close()
			}
		}
	}
	if err := mw.Close(); err != nil {
		return SubmitResult{}, err
	}

	req, err := http.NewRequest(http.MethodPost, cloudURL+"/api/v1/submissions", &body)
	if err != nil {
		return SubmitResult{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	httpClient := &http.Client{Timeout: 5 * time.Minute}
	resp, err := httpClient.Do(req)
	if err != nil {
		return SubmitResult{}, err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return SubmitResult{}, fmt.Errorf("submit failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out SubmitResult
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return SubmitResult{}, err
	}
	if out.URL != "" && strings.HasPrefix(out.URL, "/") {
		out.URL = cloudURL + out.URL
	}
	return out, nil
}
