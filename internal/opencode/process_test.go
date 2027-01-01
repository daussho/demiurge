package opencode

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/daussho/demiurge/internal/harness"
)

func TestConnectOrStartDoesNotOwnExistingServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/info" {
			_, _ = w.Write([]byte(`{"version":"2.6.7"}`))
		}
	}))
	defer server.Close()
	client, owned, err := ConnectOrStart(t.Context(), server.URL, "", true)
	if err != nil || client == nil || owned != nil {
		t.Fatalf("client %v owned %v err %v", client, owned, err)
	}
	owned.Close()
	if err := client.Verify(t.Context()); err != nil {
		t.Fatal("external server was stopped:", err)
	}
}

func TestRealServerAutoSpawn(t *testing.T) {
	if os.Getenv("DEMI_TEST_OPENCODE") != "1" {
		t.Skip("set DEMI_TEST_OPENCODE=1 to run isolated OpenCode integration")
	}
	if _, err := exec.LookPath("opencode"); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, key := range []string{"DATA", "CONFIG", "CACHE", "STATE"} {
		t.Setenv("XDG_"+key+"_HOME", filepath.Join(root, key))
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "http://" + listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	client, owned, err := ConnectOrStart(t.Context(), address, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer owned.Close()
	if owned == nil {
		t.Fatal("expected owned server")
	}
	if err := client.Verify(t.Context()); err != nil {
		t.Fatal(err)
	}
	session, err := client.CreateSession(t.Context(), client.NewSessionID(), "Exploration", root)
	if err != nil || session.WorkingDirectory != root {
		t.Fatalf("session = %+v, %v", session, err)
	}
	snapshot, err := client.Snapshot(t.Context(), session.ID)
	if err != nil || snapshot.Runtime != "IDLE" {
		t.Fatalf("session snapshot = %+v, %v", snapshot, err)
	}
	streamCtx, cancelStream := context.WithCancel(t.Context())
	defer cancelStream()
	ready := make(chan struct{})
	events := make(chan harness.Observation, 10)
	done := make(chan error, 1)
	go func() {
		done <- client.Stream(streamCtx, func() error { close(ready); return nil }, func(event harness.Observation) { events <- event })
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("event stream: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("event stream did not connect")
	}
	// Create a form with a distinctive ID and check that the global stream
	// delivers it without submitting a prompt or invoking a model.
	var form struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	err = client.call(t.Context(), http.MethodPost, "/api/session/"+session.ID+"/form", map[string]any{
		"title": "Test", "fields": []any{map[string]any{"key": "answer", "type": "string"}},
	}, &form)
	if err != nil {
		t.Fatalf("create form: %v", err)
	}
	select {
	case event := <-events:
		if event.SessionID != session.ID || event.Kind != "FORM" || event.RequestID != form.Data.ID {
			t.Fatalf("form event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("form event was not delivered")
	}
	snapshot, err = client.Snapshot(t.Context(), session.ID)
	if err != nil || len(snapshot.Forms) != 1 || snapshot.Forms[0] != form.Data.ID {
		t.Fatalf("pending form snapshot = %+v, %v", snapshot, err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, address+"/api/session/"+session.ID+"/form/"+form.Data.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("opencode", client.password)
	response, err := client.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		t.Fatalf("cancel form status = %d", response.StatusCode)
	}
	select {
	case event := <-events:
		if event.Kind != "FORM" || !event.Resolved || event.RequestID != form.Data.ID || event.SessionID != session.ID {
			t.Fatalf("form cancellation event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("form cancellation event was not delivered")
	}
	secondRoot := filepath.Join(root, "second-project")
	if err := os.MkdirAll(secondRoot, 0700); err != nil {
		t.Fatal(err)
	}
	second, err := client.CreateSession(t.Context(), client.NewSessionID(), "Second project", secondRoot)
	if err != nil {
		t.Fatal(err)
	}
	var secondForm struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := client.call(t.Context(), http.MethodPost, "/api/session/"+second.ID+"/form", map[string]any{
		"title": "Second question", "fields": []any{map[string]any{"key": "answer", "type": "string"}},
	}, &secondForm); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.Kind != "FORM" || event.SessionID != second.ID || event.RequestID != secondForm.Data.ID {
			t.Fatalf("second project event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("second project event was not delivered")
	}
	cancelStream()
	if err := <-done; err == nil {
		t.Fatal("cancelled event stream returned no error")
	}
	viewerURL, err := client.ViewerURL(t.Context(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(viewerURL)
	if err != nil || target.Query().Get("session") != session.ID {
		t.Fatalf("viewer session URL = %q, %v", viewerURL, err)
	}
	fragment, err := url.ParseQuery(target.Fragment)
	if err != nil || fragment.Get("pair") == "" {
		t.Fatalf("viewer pairing fragment = %q, %v", target.Fragment, err)
	}
	owned.Close()
	if err := client.Verify(t.Context()); err == nil {
		t.Fatal("owned server did not stop")
	}
}

func TestConnectOrStartOccupiedPortAndDisabled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()
	if _, owned, err := ConnectOrStart(t.Context(), server.URL, "", true); err == nil || owned != nil {
		t.Fatalf("must not spawn on occupied port: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "http://" + listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	client, owned, err := ConnectOrStart(context.Background(), address, "", false)
	if err != nil || client == nil || owned != nil {
		t.Fatalf("disabled spawn: %v", err)
	}
}
