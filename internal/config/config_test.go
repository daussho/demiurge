package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaultsAndPreservesConfig(t *testing.T) {
	t.Setenv("DEMI_OPENCODE_URL", "")
	dir := t.TempDir()
	config, err := Load(dir)
	if err != nil || !config.OpenCode.SpawnIfMissing || config.OpenCode.URL != "http://127.0.0.1:4096" {
		t.Fatalf("default config = %+v, %v", config, err)
	}
	path := filepath.Join(dir, "config.yaml")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("config permissions = %v, %v", info, err)
	}
	custom := "opencode:\n  url: http://127.0.0.1:1234\n  spawn_if_missing: false\n"
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEMI_OPENCODE_URL", "http://127.0.0.1:9999")
	config, err = Load(dir)
	if err != nil || config.OpenCode.SpawnIfMissing || config.OpenCode.URL != "http://127.0.0.1:9999" {
		t.Fatalf("custom config = %+v, %v", config, err)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != custom {
		t.Fatal("existing config was changed")
	}
	if err := os.WriteFile(path, []byte("unknown: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "invalid config.yaml") {
		t.Fatalf("invalid config error: %v", err)
	}
}

func TestDecisionConfigDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil || cfg.Decision.Enabled || cfg.Decision.DebounceSeconds != 60 ||
		cfg.Decision.Provider != "ollaya" || cfg.Decision.BaseURL != "http://127.0.0.1:11435" || cfg.Decision.Model != "laya:multilingual" {
		t.Fatalf("decision defaults = %+v, %v", cfg.Decision, err)
	}
	path := filepath.Join(dir, "config.yaml")
	for _, content := range []string{
		"decision:\n  enabled: true\n",
		"decision:\n  debounce_seconds: 0\n",
		"decision:\n  debounce_seconds: 3601\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil {
			t.Fatalf("invalid decision config accepted: %s", content)
		}
	}
	if err := os.WriteFile(path, []byte("decision:\n  enabled: true\n  base_url: http://127.0.0.1:1234/v1\n  model: local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(dir)
	if err != nil || !cfg.Decision.Enabled || cfg.Decision.DebounceSeconds != 60 {
		t.Fatalf("decision config = %+v, %v", cfg.Decision, err)
	}
	compatible := "decision:\n  enabled: true\n  provider: openai-compatible\n  base_url: http://127.0.0.1:8081/v1\n  model: local\n  max_tokens: 1024\n  thinking_mode: think\n"
	if err := os.WriteFile(path, []byte(compatible), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(dir)
	if err != nil || cfg.Decision.Provider != "openai-compatible" ||
		cfg.Decision.BaseURL != "http://127.0.0.1:8081/v1" ||
		cfg.Decision.MaxTokens != 1024 || cfg.Decision.ThinkingMode != "think" {
		t.Fatalf("OpenAI-compatible config = %+v, %v", cfg.Decision, err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(compatible, "thinking_mode: think", "thinking_mode: maybe", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("invalid thinking mode accepted")
	}
	openRouterDecisions := "decision:\n  enabled: true\n  provider: openrouter-decisions\n  model: typesafe/jev-1.16\n"
	if err := os.WriteFile(path, []byte(openRouterDecisions), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENROUTER_API_KEY", "")
	if _, err := Load(dir); err == nil {
		t.Fatal("OpenRouter Decisions config without key accepted")
	}
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	cfg, err = Load(dir)
	if err != nil || cfg.Decision.APIKeyEnv != "OPENROUTER_API_KEY" {
		t.Fatalf("OpenRouter Decisions config = %+v, %v", cfg.Decision, err)
	}
}
