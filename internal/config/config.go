package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

const Address = "127.0.0.1:7890"

func DataDir() (string, error) {
	if override := os.Getenv("DEMI_HOME"); override != "" {
		return filepath.Abs(override)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".demiurge"), nil
}

type Config struct {
	OpenCode struct {
		URL            string `yaml:"url"`
		SpawnIfMissing bool   `yaml:"spawn_if_missing"`
	} `yaml:"opencode"`
}

const defaultConfig = `# OpenCode is started by Demiurge only if the configured port is free.
opencode:
  url: http://127.0.0.1:4096
  spawn_if_missing: true
`

// Load creates a default file only if none exists. Environment variables
// retain compatibility with existing installations and override the URL.
func Load(dir string) (Config, error) {
	var cfg Config
	path := filepath.Join(dir, "config.yaml")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, writeErr := f.WriteString(defaultConfig)
		closeErr := f.Close()
		if writeErr != nil {
			return cfg, writeErr
		}
		if closeErr != nil {
			return cfg, closeErr
		}
	} else if !errors.Is(err, os.ErrExist) {
		return cfg, err
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("invalid config.yaml: %w", err)
	}
	if value := os.Getenv("DEMI_OPENCODE_URL"); value != "" {
		cfg.OpenCode.URL = value
	}
	return cfg, nil
}
