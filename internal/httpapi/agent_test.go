package httpapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
)

func TestAgentScopeAndActivity(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	workspace, err := db.CreateWorkspace(ctx, store.Workspace{Name: "work", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(ctx, store.Task{WorkspaceID: workspace.ID, Title: "Task"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeHarness{items: map[string]harness.Session{"ses_existing": {ID: "ses_existing", WorkingDirectory: workspace.RootDir}}}
	handler := New(Options{Store: db, Authority: "localhost:7890", SPA: http.NotFoundHandler(), Adapters: []harness.Adapter{{Type: "opencode", InstanceKey: "server", Client: fake}}, AgentCredential: "secret"})
	send := func(method, path, body, token string) int {
		req := httptest.NewRequest(method, "http://localhost:7890/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if status := send("PATCH", "/tasks/1", `{"title":"Updated"}`, "wrong"); status != 401 {
		t.Fatalf("invalid token status %d", status)
	}
	if status := send("PATCH", "/tasks/1", `{"lifecycle":"IN_PROGRESS"}`, "secret"); status != 403 {
		t.Fatalf("lifecycle status %d", status)
	}
	if status := send("POST", "/tasks/1/start", "", "secret"); status != 403 {
		t.Fatalf("start status %d", status)
	}
	if status := send("PATCH", "/tasks/1", `{"title":"Updated"}`, "secret"); status != 200 {
		t.Fatalf("update status %d", status)
	}
	if status := send("POST", "/tasks/1/sessions", `{"session_id":"ses_existing"}`, "secret"); status != 400 {
		t.Fatalf("implicit binding status %d", status)
	}
	if status := send("POST", "/tasks/1/sessions", `{"session_id":"ses_existing","harness_type":"opencode","instance_key":"server"}`, "secret"); status != 201 {
		t.Fatalf("binding status %d", status)
	}
	activities, err := db.Activities(ctx, task.ID)
	if err != nil || len(activities) != 3 || activities[0].Actor != "agent" || activities[1].Actor != "agent" {
		t.Fatalf("activities = %+v, %v", activities, err)
	}
	updated, err := db.Task(ctx, task.ID)
	if err != nil || updated.Lifecycle != "TODO" {
		t.Fatalf("task = %+v, %v", updated, err)
	}
}
