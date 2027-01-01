package opencode

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/daussho/demiurge/internal/harness"
)

func TestMonitorSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/ses_one":
			_, _ = fmt.Fprint(w, `{"data":{"id":"ses_one","location":{"directory":"/work"}}}`)
		case "/api/session/active":
			_, _ = fmt.Fprint(w, `{"data":{"ses_one":{"type":"running"}}}`)
		case "/api/session/ses_one/permission":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"per_1","sessionID":"ses_one"}]}`)
		case "/api/session/ses_one/form":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"form_1","sessionID":"ses_one"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Snapshot(t.Context(), "ses_one")
	want := harness.Snapshot{Runtime: "RUNNING", Permissions: []string{"per_1"}, Forms: []string{"form_1"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot = %+v, %v", got, err)
	}
}

func TestMonitorEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"session.status\",\"data\":{\"sessionID\":\"ses_one\",\"status\":{\"type\":\"busy\"}}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"permission.asked\",\"data\":{\"sessionID\":\"ses_one\",\"id\":\"per_1\"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"permission.replied\",\"data\":{\"sessionID\":\"ses_one\",\"requestID\":\"per_1\"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"form.created\",\"data\":{\"form\":{\"sessionID\":\"ses_one\",\"id\":\"form_1\"}}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"form.cancelled\",\"data\":{\"sessionID\":\"ses_one\",\"id\":\"form_1\"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"session.status\",\"data\":{\"sessionID\":\"ses_one\",\"status\":{\"type\":\"idle\"}}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"unknown\"}\n\n")
	}))
	defer server.Close()
	client, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	connected := false
	var got []harness.Observation
	err = client.Stream(t.Context(), func() error { connected = true; return nil }, func(o harness.Observation) { got = append(got, o) })
	want := []harness.Observation{
		{SessionID: "ses_one", Runtime: "RUNNING"},
		{SessionID: "ses_one", Kind: "PERMISSION", RequestID: "per_1"},
		{SessionID: "ses_one", Kind: "PERMISSION", RequestID: "per_1", Resolved: true},
		{SessionID: "ses_one", Kind: "FORM", RequestID: "form_1"},
		{SessionID: "ses_one", Kind: "FORM", RequestID: "form_1", Resolved: true},
		{SessionID: "ses_one", Runtime: "IDLE"},
	}
	if !connected || err == nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("connected=%v events=%+v err=%v", connected, got, err)
	}
}
