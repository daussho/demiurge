package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpDocumentsCommands(t *testing.T) {
	var out bytes.Buffer
	if err := showHelp(&out, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sync-skill", "version", "update", "workspace list", "harness list", "task list", "task get", "task create", "task update", "task bind-session", "--session-id", "lifecycle"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help missing %q", want)
		}
	}
	if err := showHelp(&out, []string{"unknown"}); err == nil {
		t.Fatal("unknown help topic accepted")
	}
}
