package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestClientSessionContract(t *testing.T) {
	sessions := map[string]sessionData{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "opencode" || password != "secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/info":
			_ = json.NewEncoder(w).Encode(map[string]string{"version": SupportedVersion})
		case r.Method == "POST" && r.URL.Path == "/api/session":
			var payload struct {
				ID       string            `json:"id"`
				Title    string            `json:"title"`
				Location map[string]string `json:"location"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
				return
			}
			if _, ok := sessions[payload.ID]; !ok {
				var session sessionData
				session.ID, session.Title, session.Location.Directory = payload.ID, payload.Title, payload.Location["directory"]
				sessions[payload.ID] = session
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": sessions[payload.ID]})
		case r.Method == "GET" && r.URL.Path == "/api/session/ses_first":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": sessions["ses_first"]})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := client.Verify(ctx); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"/first", "/second"} {
		id := "ses_first"
		if root == "/second" {
			id = "ses_second"
		}
		session, err := client.CreateSession(ctx, id, "explore", root)
		if err != nil || session.WorkingDirectory != root {
			t.Fatalf("create = %+v, %v", session, err)
		}
		retry, err := client.CreateSession(ctx, id, "ignored", root)
		if err != nil || retry.Title != "explore" {
			t.Fatalf("retry = %+v, %v", retry, err)
		}
	}
	got, err := client.GetSession(ctx, "ses_first")
	if err != nil || got.ID != "ses_first" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := client.GetSession(ctx, "ses_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session: %v", err)
	}
	if _, err := client.GetSession(ctx, "../other"); err == nil {
		t.Fatal("invalid session ID accepted")
	}
	if _, err := client.CreateSession(ctx, "ses_first", "", "/first"); err == nil {
		t.Fatal("empty title accepted")
	}
}

func TestViewerURLTargetsExistingSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/ses_target":
			_, _ = w.Write([]byte(`{"data":{"id":"ses_target","location":{"directory":"/target"}}}`))
		case "/api/pair":
			_, _ = w.Write([]byte(`{"code":"test-code"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	address, err := client.ViewerURL(t.Context(), "ses_target")
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(address)
	if err != nil || target.Query().Get("session") != "ses_target" || target.Fragment != "pair=test-code" {
		t.Fatalf("unexpected viewer URL: %q, %v", address, err)
	}
	if _, err := client.ViewerURL(t.Context(), "ses_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session: %v", err)
	}
}

func TestRejectNonlocalAndUnexpectedVersion(t *testing.T) {
	for _, base := range []string{"http://example.com:80", "http://localhost:80", "https://127.0.0.1:80", "http://127.0.0.1:80/path", "http://user@127.0.0.1:80"} {
		if _, err := New(base, ""); err == nil {
			t.Errorf("accepted %s", base)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"1.0.0"}`))
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Verify(context.Background()); !errors.Is(err, ErrVersion) {
		t.Fatalf("version error = %v", err)
	}
}
