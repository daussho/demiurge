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
	Decision struct {
		Enabled         bool   `yaml:"enabled"`
		BaseURL         string `yaml:"base_url"`
		Model           string `yaml:"model"`
		APIKeyEnv       string `yaml:"api_key_env"`
		DebounceSeconds int    `yaml:"debounce_seconds"`
	} `yaml:"decision"`
}

const defaultConfig = `# OpenCode is started by Demiurge only if the configured port is free.
opencode:
  url: http://127.0.0.1:4096
  spawn_if_missing: true
# Decision model is opt-in; configure endpoint and model before enabling.
decision:
  enabled: false
  base_url: http://127.0.0.1:11435
  model: laya:multilingual
  debounce_seconds: 60
`

// Load creates a default file only if none exists. Environment variables
// retain compatibility with existing installations and override the URL.
func Load(dir string) (Config, error) {
	var cfg Config
	cfg.Decision.DebounceSeconds = 60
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
	if cfg.Decision.DebounceSeconds < 1 || cfg.Decision.DebounceSeconds > 3600 {
		return cfg, errors.New("decision.debounce_seconds must be between 1 and 3600")
	}
	if cfg.Decision.Enabled && (cfg.Decision.BaseURL == "" || cfg.Decision.Model == "") {
		return cfg, errors.New("decision.base_url and decision.model are required when enabled")
	}
	if value := os.Getenv("DEMI_OPENCODE_URL"); value != "" {
		cfg.OpenCode.URL = value
	}
	return cfg, nil
}
