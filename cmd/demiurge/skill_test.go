package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/daussho/demiurge/skills/demiurge"
)

func TestSyncSkillPreservesExisting(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "opencode", "skills", "demiurge", "SKILL.md")
	var out bytes.Buffer
	if err := syncSkill(dir, false, &out); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(content, demiurge.Content) {
		t.Fatalf("installed content: %v", err)
	}
	if err := syncSkill(dir, false, &out); err != nil {
		t.Fatalf("repeat install: %v", err)
	}
	if err := os.WriteFile(target, []byte("custom skill"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := syncSkill(dir, false, &out); err == nil {
		t.Fatal("overwrote a custom skill")
	}
	content, _ = os.ReadFile(target)
	if string(content) != "custom skill" {
		t.Fatal("custom skill was changed")
	}
	if err := syncSkill(dir, true, &out); err != nil {
		t.Fatal(err)
	}
	content, _ = os.ReadFile(target)
	if !bytes.Equal(content, demiurge.Content) {
		t.Fatal("force did not update skill")
	}
}

func TestRunSyncSkillUsesXDG(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := runSyncSkill(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "opencode", "skills", "demiurge", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := runSyncSkill([]string{"--unknown"}); err == nil {
		t.Fatal("unknown option accepted")
	}
}
