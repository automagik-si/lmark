package record

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func compareChanges(dir string, before, after tree, from, to time.Time) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "changes.jsonl unavailable"
	}
	defer root.Close()
	var logged []string
	files := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() != "changes.jsonl" || !d.Type().IsRegular() {
			return nil
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		files++
		return scanLines(f, func(raw []byte) error {
			var e struct {
				Path      string    `json:"path"`
				Timestamp time.Time `json:"timestamp"`
			}
			if json.Unmarshal(raw, &e) != nil || e.Path == "" || e.Timestamp.IsZero() {
				return fs.ErrInvalid
			}
			if !e.Timestamp.After(from) || e.Timestamp.After(to) {
				return nil
			}
			path := filepath.Clean(strings.TrimPrefix(e.Path, "/work/"))
			if !filepath.IsLocal(path) {
				return fs.ErrInvalid
			}
			for _, part := range strings.Split(path, "/") {
				if excluded(part) {
					return nil
				}
			}
			logged = append(logged, path)
			return nil
		})
	})
	switch {
	case err != nil:
		return "changes.jsonl has unreadable or unaligned entries"
	case files == 0:
		return "changes.jsonl absent"
	default:
		return snapshotComparison(changedPaths(before, after), logged)
	}
}
