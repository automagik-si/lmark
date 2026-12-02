// Package config manages ~/.lmark/config.json and root data paths.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

type Config struct {
	User           string `json:"user"`
	CloudURL       string `json:"cloud_url,omitempty"`
	CloudToken     string `json:"cloud_token,omitempty"`
	DefaultHarness string `json:"default_harness,omitempty"`
	DefaultModel   string `json:"default_model,omitempty"`
}

// HomeDir returns LMARK_HOME if set, otherwise ~/.lmark.
func HomeDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("LMARK_HOME")); v != "" {
		return v, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".lmark"), nil
}

func ConfigPath() (string, error) {
	dir, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func DefaultUser() string {
	if u := strings.TrimSpace(os.Getenv("LMARK_USER")); u != "" {
		return u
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
			CloudURL: "https://lmark.automagik.si",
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
		c.CloudURL = "https://lmark.automagik.si"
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
