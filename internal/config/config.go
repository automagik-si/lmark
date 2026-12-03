// Package config manages ~/.realism-bench/config.json and root data paths.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

const (
	DefaultSuiteVersion = "1.0"
	DefaultCloudURL     = "https://realism.automagik.si"
)

type Config struct {
	User           string `json:"user"`
	CloudURL       string `json:"cloud_url,omitempty"`
	CloudToken     string `json:"cloud_token,omitempty"`
	DefaultHarness string `json:"default_harness,omitempty"`
	DefaultModel   string `json:"default_model,omitempty"`
}

// HomeDir returns REALISM_BENCH_HOME or LMARK_HOME if set, otherwise ~/.realism-bench.
func HomeDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("REALISM_BENCH_HOME")); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(os.Getenv("LMARK_HOME")); v != "" {
		return v, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".realism-bench"), nil
}

// LegacyLmarkHome returns ~/.lmark when it exists (for read-only legacy run visibility).
func LegacyLmarkHome() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(h, ".lmark")
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		return p
	}
	return ""
}

func ConfigPath() (string, error) {
	dir, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func DefaultUser() string {
	for _, k := range []string{"REALISM_BENCH_USER", "LMARK_USER"} {
		if u := strings.TrimSpace(os.Getenv(k)); u != "" {
			return u
		}
	}
	if cur, err := user.Current(); err == nil && cur.Username != "" {
		return cur.Username
	}
	return "anonymous"
}

func Load() (Config, error) {
	p, err := ConfigPath()
	if err != nil {
		return Config{}, err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return Config{
			User:     DefaultUser(),
			CloudURL: DefaultCloudURL,
		}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(c.User) == "" {
		c.User = DefaultUser()
	}
	if strings.TrimSpace(c.CloudURL) == "" {
		c.CloudURL = DefaultCloudURL
	}
	return c, nil
}

func Save(c Config) error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, '\n'), 0o600)
}
