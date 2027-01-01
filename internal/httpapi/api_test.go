package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/daussho/demiurge/internal/store"
)

func TestBoardAPI(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(root, "demiurge.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, "localhost:7890", http.NotFoundHandler())
	server := httptest.NewServer(handler)
	defer server.Close()
	send := func(method, path, body, origin string) *http.Response {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "localhost:7890"
		req.Header.Set("Origin", origin)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { response.Body.Close() })
		return response
	}
	check := func(method, path, body string, status int) {
		t.Helper()
		response := send(method, path, body, "")
		defer response.Body.Close()
		if response.StatusCode != status {
			t.Fatalf("%s %s status = %d, want %d", method, path, response.StatusCode, status)
		}
	}
	const api = "/api/v1"
	response := send("GET", api+"/board/events", "", "")
	defer response.Body.Close()
	events := bufio.NewReader(response.Body)
	if line, err := events.ReadString('\n'); err != nil || line != "event: ready\n" {
		t.Fatalf("first SSE line %q: %v", line, err)
	}
	workspace, _ := json.Marshal(store.Workspace{Name: "Work", RootDir: root})
	check("POST", api+"/workspaces", string(workspace), 201)
	for _, expected := range []string{"data: {}\n", "\n", "event: changed\n"} {
		if line, err := events.ReadString('\n'); err != nil || line != expected {
			t.Fatalf("SSE line %q, want %q: %v", line, expected, err)
		}
	}
	check("GET", api+"/workspaces", "", 200)
	check("PATCH", api+"/workspaces/1", `{"name":"Renamed"}`, 200)
	check("POST", api+"/projects", `{"workspace_id":1,"name":"My project"}`, 201)
	check("GET", api+"/projects?workspace_id=1", "", 200)
	check("POST", api+"/tasks", `{"workspace_id":1,"project_id":1,"title":"Capture idea"}`, 201)
	check("GET", api+"/tasks?workspace_id=1&project_id=1", "", 200)
	check("GET", api+"/tasks/1", "", 200)
	check("PATCH", api+"/tasks/1", `{"title":"Discuss idea","project_id":null,"lifecycle":"COMPLETED"}`, 200)
	check("GET", api+"/tasks/1/activities", "", 200)
	check("GET", api+"/tasks/999", "", 404)
	check("GET", api+"/tasks/invalid", "", 400)
	check("POST", api+"/tasks", "", 415)
	check("POST", api+"/tasks", `{"title":`, 400)
	check("GET", "/api/tasks", "", 404)
	blocked := send("PATCH", api+"/tasks/1", `{"lifecycle":"IN_PROGRESS"}`, "https://example.com")
	if blocked.StatusCode != 403 {
		t.Fatalf("cross-origin mutation status = %d", blocked.StatusCode)
	}
}
