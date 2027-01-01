package decision

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEvaluateTypedDecision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/decide" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if _, ok := payload["questions"]; !ok {
			t.Error("missing typed questions")
		}
		_, _ = fmt.Fprint(w, `{"model":"laya:en","state_truncated":false,"answers":{"outcome":{"type":"choice","choice":"RESULT_READY","confidence":0.8}}}`)
	}))
	defer server.Close()
	client, err := New(server.URL, "laya", "secret")
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Evaluate(t.Context(), Input{Task: Task{Title: "Task"}, LatestTurn: Turn{ID: "turn-1"}})
	if err != nil || result.Outcome != "RESULT_READY" || result.Model != "laya:en" || result.Confidence != .8 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if _, err := client.Evaluate(t.Context(), Input{LatestTurn: Turn{ID: "t", UserMessage: strings.Repeat("x", 8193)}}); err == nil {
		t.Fatal("oversized input accepted")
	}
}

func TestEvaluateRejectsInvalidResponses(t *testing.T) {
	for _, body := range []string{
		`{"model":"laya","state_truncated":true,"answers":{"outcome":{"type":"choice","choice":"RESULT_READY","confidence":0.8}}}`,
		`{"model":"laya","state_truncated":false,"answers":{"outcome":{"type":"choice","choice":"COMPLETED","confidence":0.8}}}`,
		`{"model":"laya","state_truncated":false,"answers":{"outcome":{"type":"choice","choice":"NO_ACTION"}}}`,
		`{"model":"laya","state_truncated":false,"answers":{"outcome":{"type":"choice","choice":"NO_ACTION","confidence":2}}}`,
		`{}`,
	} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprint(w, body)
			}))
			defer server.Close()
			client, err := New(server.URL, "laya", "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Evaluate(t.Context(), Input{LatestTurn: Turn{ID: "t"}}); err == nil {
				t.Fatal("invalid result accepted")
			}
		})
	}
	if _, err := New("http://example.com", "model", "secret"); err == nil {
		t.Fatal("insecure remote endpoint accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com", http.StatusFound)
	}))
	defer server.Close()
	client, err := New(server.URL, "laya", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Evaluate(t.Context(), Input{LatestTurn: Turn{ID: "t"}}); err == nil {
		t.Fatal("redirect accepted")
	}
}
