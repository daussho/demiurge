package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
)

type fakeHarness struct {
	calls int
	fail  bool
	items map[string]harness.Session
}

func (f *fakeHarness) NewSessionID() string         { return "fake-id" }
func (f *fakeHarness) Verify(context.Context) error { return nil }
func (f *fakeHarness) GetSession(_ context.Context, id string) (harness.Session, error) {
	s, ok := f.items[id]
	if !ok {
		return s, harness.ErrNotFound
	}
	return s, nil
}
func (f *fakeHarness) CreateSession(_ context.Context, id, title, directory string) (harness.Session, error) {
	f.calls++
	s := harness.Session{ID: id, Title: title, WorkingDirectory: directory}
	f.items[id] = s
	if f.fail {
		f.fail = false
		return harness.Session{}, harness.ErrUnavailable
	}
	return s, nil
}

func TestSessionStartRetryAndBinding(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(root, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace, err := db.CreateWorkspace(ctx, store.Workspace{Name: "work", RootDir: root})
	if err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(ctx, store.Task{WorkspaceID: workspace.ID, Title: "Explore"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeHarness{items: map[string]harness.Session{}, fail: true}
	handler := NewWithHarness(db, "localhost:7890", http.NotFoundHandler(), fake, "test-instance")
	send := func(method, path, body string) int {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost:7890"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	const path = "/api/v1/tasks/1"
	if got := send("POST", path+"/start", ""); got != 502 {
		t.Fatalf("timeout status %d", got)
	}
	pending, err := db.Sessions(ctx, task.ID)
	if err != nil || len(pending) != 1 || pending[0].State != "PENDING" {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if got := send("POST", path+"/start", ""); got != 200 {
		t.Fatalf("retry status %d", got)
	}
	if got := send("POST", path+"/start", ""); got != 200 || fake.calls != 2 || len(fake.items) != 1 {
		t.Fatalf("duplicate start status %d, calls %d, sessions %d", got, fake.calls, len(fake.items))
	}
	updated, err := db.Task(ctx, task.ID)
	if err != nil || updated.Lifecycle != "IN_PROGRESS" {
		t.Fatalf("task = %+v, %v", updated, err)
	}
	if got := send("GET", path+"/sessions", ""); got != 200 {
		t.Fatalf("list status %d", got)
	}
	fake.items["other"] = harness.Session{ID: "other", WorkingDirectory: "/tmp"}
	if got := send("POST", path+"/sessions", `{"session_id":"other"}`); got != 201 {
		t.Fatalf("bind status %d", got)
	}
	if got := send("POST", path+"/sessions", `{"session_id":"other"}`); got != 409 {
		t.Fatalf("duplicate bind status %d", got)
	}
	if got := send("POST", path+"/start", ""); got != 409 {
		t.Fatalf("multiple sessions status %d", got)
	}
	if got := send("POST", path+"/sessions", `{"session_id":"missing"}`); got != 404 {
		t.Fatalf("missing session status %d", got)
	}
	if _, err := db.Task(ctx, 999); err == nil {
		t.Fatal("missing task accepted")
	}
}
