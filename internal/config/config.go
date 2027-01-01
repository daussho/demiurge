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
		Provider        string `yaml:"provider"`
		BaseURL         string `yaml:"base_url"`
		Model           string `yaml:"model"`
		APIKeyEnv       string `yaml:"api_key_env"`
		MaxTokens       int    `yaml:"max_tokens"`
		ThinkingMode    string `yaml:"thinking_mode"`
		DebounceSeconds int    `yaml:"debounce_seconds"`
	} `yaml:"decision"`
}

const defaultConfig = `# OpenCode is started by Demiurge only if the configured port is free.
opencode:
  url: http://127.0.0.1:4096
  spawn_if_missing: true
# provider selects the API/model interface, not just the model vendor:
# ollaya and openrouter-decisions use typed decision APIs;
# openai-compatible uses chat completions with JSON Schema (e.g. llama.cpp/OpenRouter).
decision:
  enabled: false
  provider: ollaya
  base_url: http://127.0.0.1:11435
  model: laya:multilingual
  max_tokens: 1024
  thinking_mode: auto
  debounce_seconds: 60
`

// Load creates a default file only if none exists. Environment variables
// retain compatibility with existing installations and override the URL.
func Load(dir string) (Config, error) {
	var cfg Config
	cfg.Decision.Provider = "ollaya"
	cfg.Decision.MaxTokens = 1024
	cfg.Decision.ThinkingMode = "auto"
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
	switch cfg.Decision.Provider {
	case "ollaya", "openrouter", "openrouter-decisions", "openai-compatible":
	default:
		return cfg, errors.New("decision.provider must be ollaya, openrouter-decisions, or openai-compatible")
	}
	if cfg.Decision.Enabled && cfg.Decision.Model == "" {
		return cfg, errors.New("decision.model is required when enabled")
	}
	if cfg.Decision.Enabled && cfg.Decision.Provider == "ollaya" && cfg.Decision.BaseURL == "" {
		return cfg, errors.New("decision.base_url is required for the ollaya provider")
	}
	if cfg.Decision.Enabled && cfg.Decision.Provider == "openai-compatible" && cfg.Decision.BaseURL == "" {
		return cfg, errors.New("decision.base_url is required for the openai-compatible provider")
	}
	if cfg.Decision.Enabled && (cfg.Decision.Provider == "openrouter" || cfg.Decision.Provider == "openrouter-decisions") {
		if cfg.Decision.APIKeyEnv == "" {
			cfg.Decision.APIKeyEnv = "OPENROUTER_API_KEY"
		}
		if os.Getenv(cfg.Decision.APIKeyEnv) == "" {
			return cfg, fmt.Errorf("decision provider openrouter requires %s", cfg.Decision.APIKeyEnv)
		}
	}
	if cfg.Decision.Enabled && cfg.Decision.Provider == "openai-compatible" {
		if cfg.Decision.MaxTokens < 64 || cfg.Decision.MaxTokens > 8192 {
			return cfg, errors.New("decision.max_tokens must be between 64 and 8192")
		}
		if cfg.Decision.APIKeyEnv != "" && os.Getenv(cfg.Decision.APIKeyEnv) == "" {
			return cfg, fmt.Errorf("decision provider openai-compatible requires %s", cfg.Decision.APIKeyEnv)
		}
		thinkingMode, err := decisionThinkingMode(cfg.Decision.ThinkingMode)
		if err != nil {
			return cfg, err
		}
		cfg.Decision.ThinkingMode = thinkingMode
	}
	if value := os.Getenv("DEMI_OPENCODE_URL"); value != "" {
		cfg.OpenCode.URL = value
	}
	return cfg, nil
}

func decisionThinkingMode(mode string) (string, error) {
	if mode == "" {
		return "auto", nil
	}
	switch mode {
	case "auto", "think", "no_think":
		return mode, nil
	default:
		return "", errors.New("decision.thinking_mode must be auto, think, or no_think")
	}
}
