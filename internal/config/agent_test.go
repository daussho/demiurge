package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentCredentialPersists(t *testing.T) {
	dir := t.TempDir()
	first, err := AgentCredential(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := AgentCredential(dir)
	if err != nil || first != second {
		t.Fatalf("credential was not preserved: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "agent-token"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("credential permissions: %v", err)
	}
}
