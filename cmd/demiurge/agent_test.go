package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daussho/demiurge/internal/httpapi"
	"github.com/daussho/demiurge/internal/store"
)

func TestAgentCLI(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	_, err = db.CreateWorkspace(t.Context(), store.Workspace{Name: "test", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = httpapi.New(httpapi.Options{Store: db, Authority: server.Listener.Addr().String(), SPA: http.NotFoundHandler(), AgentCredential: "secret"})
	server.Start()
	defer server.Close()
	run := func(args ...string) string {
		t.Helper()
		var output bytes.Buffer
		if err := runAgentCLI(t.Context(), args, server.URL, "secret", &output); err != nil {
			t.Fatal(err)
		}
		return output.String()
	}
	if output := run("task", "create", "--workspace", "1", "--title", "Test"); !strings.Contains(output, `"lifecycle":"TODO"`) {
		t.Fatalf("create: %s", output)
	}
	if output := run("task", "update", "--id", "1", "--description", "Plan"); !strings.Contains(output, `"description":"Plan"`) {
		t.Fatalf("update: %s", output)
	}
	if output := run("task", "list", "--workspace", "1"); !strings.Contains(output, `"title":"Test"`) {
		t.Fatalf("list: %s", output)
	}
	if err := runAgentCLI(t.Context(), []string{"task", "bind-session", "--id", "1"}, server.URL, "secret", &bytes.Buffer{}); err == nil {
		t.Fatal("binding without explicit identity accepted")
	}
	if err := runAgentCLI(t.Context(), []string{"task", "update", "--id", "1", "--lifecycle", "COMPLETED"}, server.URL, "secret", &bytes.Buffer{}); err == nil {
		t.Fatal("lifecycle flag accepted")
	}
}
