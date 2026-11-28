// Package preview runs and records first-light owner previews (RFC-0007).
package preview

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type config struct {
	Install string
	Build   string
	Test    string
	Serve   string
	Port    int
	Entry   string
}

type configCheck struct {
	Present     bool     `json:"present"`
	Valid       bool     `json:"valid"`
	MissingKeys []string `json:"missing_keys"`
}

func parseConfig(data []byte) (config, configCheck, error) {
	var c config
	check := configCheck{Present: true, MissingKeys: []string{}}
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

func readConfig(work string) (config, configCheck, error) {
	check := configCheck{MissingKeys: []string{}}
	root, err := os.OpenRoot(work)
	if err != nil {
		return config{}, check, err
	}
	defer root.Close()
	info, err := root.Lstat("lmark.json")
	if errors.Is(err, os.ErrNotExist) {
		return config{}, check, errors.New("workspace has no lmark.json")
	}
	if err != nil {
		return config{}, check, err
	}
	check.Present = true
	if !info.Mode().IsRegular() {
		return config{}, check, errors.New("lmark.json must be a regular file")
	}
	f, err := root.Open("lmark.json")
	if err != nil {
		return config{}, check, err
	}
	defer f.Close()
	const maxSize = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return config{}, check, err
	}
	if len(data) > maxSize {
		return config{}, check, errors.New("lmark.json exceeds 1 MiB")
	}
	return parseConfig(data)
}

var idPart = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func runSystem(id string) (string, error) {
	parts := strings.Split(id, "/")
	if len(parts) == 3 && idPart.MatchString(parts[0]) && idPart.MatchString(parts[1]) {
		n, err := strconv.Atoi(parts[2])
		if err == nil && n > 0 && strconv.Itoa(n) == parts[2] {
			return parts[1], nil
		}
	}
	return "", errors.New("expected run id <task>/<system>/<n>")
}

var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

func privateAddress(value string) (netip.Addr, error) {
	a, err := netip.ParseAddr(value)
	if err == nil && a.Zone() == "" && (a.IsLoopback() || a.IsPrivate() || tailnetRange.Contains(a)) {
		return a, nil
	}
	return netip.Addr{}, fmt.Errorf("preview address %q must be a private, tailnet or loopback IP", value)
}

const previewArtifacts = "artifacts/preview"

func logPath(name string) string {
	return filepath.ToSlash(filepath.Join(previewArtifacts, name+".log"))
}
