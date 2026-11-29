// Package app provides the submission launch contract shared by preview and app gate.
package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	Install string
	Build   string
	Test    string
	Serve   string
	Port    int
	Entry   string
}

type ConfigCheck struct {
	Present     bool     `json:"present"`
	Valid       bool     `json:"valid"`
	MissingKeys []string `json:"missing_keys"`
}

func ParseConfig(data []byte) (Config, ConfigCheck, error) {
	var c Config
	check := ConfigCheck{Present: true, MissingKeys: []string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return c, check, errors.New("lmark.json must be a JSON object")
	}
	var problems []error
	for _, f := range []struct {
		name string
		dest any
	}{
		{"install", &c.Install}, {"build", &c.Build}, {"test", &c.Test},
		{"serve", &c.Serve}, {"port", &c.Port}, {"entry", &c.Entry},
	} {
		raw, ok := fields[f.name]
		if !ok {
			check.MissingKeys = append(check.MissingKeys, f.name)
			continue
		}
		if string(raw) == "null" || json.Unmarshal(raw, f.dest) != nil {
			problems = append(problems, fmt.Errorf("invalid %q", f.name))
		} else if s, ok := f.dest.(*string); ok && strings.TrimSpace(*s) == "" {
			problems = append(problems, fmt.Errorf("empty %q", f.name))
		}
	}
	if len(check.MissingKeys) > 0 {
		problems = append(problems, fmt.Errorf("missing keys: %s", strings.Join(check.MissingKeys, ", ")))
	}
	if c.Port < 0 || c.Port > 65535 {
		problems = append(problems, errors.New("port must be in 0–65535"))
	}
	if c.Entry != "" {
		entry, err := url.ParseRequestURI(c.Entry)
		if err != nil || !strings.HasPrefix(c.Entry, "/") || strings.HasPrefix(c.Entry, "//") ||
			strings.ContainsAny(c.Entry, "#\\") || entry.Host != "" || entry.IsAbs() {
			problems = append(problems, errors.New("entry must be a local absolute URL path"))
		} else {
			c.Entry = entry.RequestURI()
		}
	}
	check.Valid = len(problems) == 0
	return c, check, errors.Join(problems...)
}

func ReadConfig(work string) (Config, ConfigCheck, error) {
	check := ConfigCheck{MissingKeys: []string{}}
	root, err := os.OpenRoot(work)
	if err != nil {
		return Config{}, check, err
	}
	defer root.Close()
	info, err := root.Lstat("lmark.json")
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, check, errors.New("workspace has no lmark.json")
	}
	if err != nil {
		return Config{}, check, err
	}
	check.Present = true
	if !info.Mode().IsRegular() {
		return Config{}, check, errors.New("lmark.json must be a regular file")
	}
	f, err := root.Open("lmark.json")
	if err != nil {
		return Config{}, check, err
	}
	defer f.Close()
	const maxSize = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return Config{}, check, err
	}
	if len(data) > maxSize {
		return Config{}, check, errors.New("lmark.json exceeds 1 MiB")
	}
	return ParseConfig(data)
}
