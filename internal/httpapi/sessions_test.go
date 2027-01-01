package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestMultipleHarnessesAndImmutableIdentity(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(root, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ws, err := db.CreateWorkspace(t.Context(), store.Workspace{Name: "work", RootDir: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"first", "second"} {
		if _, err := db.CreateTask(t.Context(), store.Task{WorkspaceID: ws.ID, Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	a := &fakeHarness{items: map[string]harness.Session{}}
	b := &fakeHarness{items: map[string]harness.Session{}, fail: true}
	handler := New(Options{Store: db, Authority: "localhost:7890", SPA: http.NotFoundHandler(), Adapters: []harness.Adapter{
		{Type: "alpha", InstanceKey: "instance", Client: a},
		{Type: "beta", InstanceKey: "instance", Client: b},
	}})
	send := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost:7890/api/v1"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	for index, kind := range []string{"alpha", "beta"} {
		body := fmt.Sprintf(`{"harness_type":%q,"instance_key":"instance","request_key":"request-key-%016d"}`, kind, index)
		r := send("POST", "/tasks/1/sessions/new", body)
		if kind == "beta" {
			if r.Code != 502 {
				t.Fatalf("uncertain create: %d %s", r.Code, r.Body.String())
			}
			r = send("POST", "/tasks/1/sessions/2/retry", "")
		}
		if r.Code != 200 {
			t.Fatalf("create %s: %d %s", kind, r.Code, r.Body.String())
		}
		retry := send("POST", "/tasks/1/sessions/new", body)
		if retry.Code != 200 {
			t.Fatalf("retry %s: %d %s", kind, retry.Code, retry.Body.String())
		}
	}
	if a.calls != 1 || b.calls != 2 || len(b.items) != 1 {
		t.Fatalf("duplicate create: %d %d", a.calls, b.calls)
	}
	r := send("GET", "/tasks/1/sessions", "")
	var sessions []store.Session
	if err := json.Unmarshal(r.Body.Bytes(), &sessions); err != nil || len(sessions) != 2 {
		t.Fatalf("sessions: %s: %v", r.Body.String(), err)
	}
	if sessions[0].HarnessType != "alpha" || sessions[1].HarnessType != "beta" || sessions[0].ExternalID != sessions[1].ExternalID {
		t.Fatalf("identities: %+v", sessions)
	}
	r = send("POST", "/tasks/2/sessions", `{"harness_type":"alpha","instance_key":"instance","session_id":"fake-id"}`)
	if r.Code != 409 {
		t.Fatalf("duplicate across tasks: %d %s", r.Code, r.Body.String())
	}
	r = send("PATCH", "/tasks/1/sessions/1", `{"harness_type":"beta"}`)
	if r.Code != 404 && r.Code != 405 {
		t.Fatalf("harness change accepted: %d", r.Code)
	}
}

func (f *fakeHarness) NewSessionID() string         { return "fake-id" }
func (f *fakeHarness) Verify(context.Context) error { return nil }
func (f *fakeHarness) ViewerURL(_ context.Context, id string) (string, error) {
	if _, ok := f.items[id]; !ok {
		return "", harness.ErrNotFound
	}
	return "http://127.0.0.1:4096/?session=" + id + "#pair=test", nil
}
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
	defer func() { _ = db.Close() }()
	workspace, err := db.CreateWorkspace(ctx, store.Workspace{Name: "work", RootDir: root})
	if err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(ctx, store.Task{WorkspaceID: workspace.ID, Title: "Explore"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeHarness{items: map[string]harness.Session{}, fail: true}
	handler := New(Options{Store: db, Authority: "localhost:7890", SPA: http.NotFoundHandler(), Adapters: []harness.Adapter{{Type: "opencode", InstanceKey: "test-instance", Client: fake}}})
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
	if got := send("POST", path+"/sessions/1/viewer", ""); got != 200 {
		t.Fatalf("viewer status %d", got)
	}
	held := "ON_HOLD"
	if _, err := db.UpdateTask(ctx, task.ID, store.TaskPatch{Lifecycle: &held}); err != nil {
		t.Fatal(err)
	}
	if got := send("POST", path+"/start", ""); got != 200 {
		t.Fatalf("resume held task status %d", got)
	}
	resumed, err := db.Task(ctx, task.ID)
	if err != nil || resumed.Lifecycle != "IN_PROGRESS" || fake.calls != 2 {
		t.Fatalf("resumed = %+v, %v, create calls %d", resumed, err, fake.calls)
	}
	if got := send("POST", "/api/v1/tasks/999/sessions/1/viewer", ""); got != 404 {
		t.Fatalf("viewer for wrong task status %d", got)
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
