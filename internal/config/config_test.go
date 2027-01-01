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
