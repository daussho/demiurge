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
	result, err := client.Evaluate(t.Context(), Input{Task: Task{Title: "Task"}, RecentTurns: []Turn{{ID: "turn-1"}}})
	if err != nil || result.Outcome != "RESULT_READY" || result.Model != "laya:en" || result.Confidence != .8 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	bounded := BoundInput(Input{RecentTurns: []Turn{{ID: "t", UserMessage: strings.Repeat("x", 1025)}}})
	if got := len([]rune(bounded.RecentTurns[0].UserMessage)); got != 100 {
		t.Fatalf("user message was not bounded: %d runes", got)
	}
	if _, err := client.Evaluate(t.Context(), Input{RecentTurns: []Turn{
		{ID: "one", UserMessage: strings.Repeat("x", 190), AssistantFinal: strings.Repeat("x", 380)},
		{ID: "two", UserMessage: strings.Repeat("x", 190), AssistantFinal: strings.Repeat("x", 380)},
		{ID: "three", UserMessage: strings.Repeat("x", 190), AssistantFinal: strings.Repeat("x", 380)},
	}}); err != nil {
		t.Fatalf("bounded aggregate rejected: %v", err)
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
			if _, err := client.Evaluate(t.Context(), Input{RecentTurns: []Turn{{ID: "t"}}}); err == nil {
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
	if _, err := client.Evaluate(t.Context(), Input{RecentTurns: []Turn{{ID: "t"}}}); err == nil {
		t.Fatal("redirect accepted")
	}
}

func TestOpenRouterTypedDecisionResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/decisions" || r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("unexpected OpenRouter request: %s", r.URL.String())
		}
		_, _ = fmt.Fprint(w, `{"id":"gen-dec-test","model":"typesafe/jev-1.16","provider":"TypeSafe","answers":{"outcome":{"type":"choice","choice":"NEEDS_INPUT","confidence":0.92,"probabilities":{"NEEDS_INPUT":0.92,"RESULT_READY":0.02,"NO_ACTION":0.03,"UNKNOWN":0.03}}},"usage":{"input_tokens":100,"output_tokens":0,"cost":0.00001}}`)
	}))
	defer server.Close()
	client, err := NewEndpoint(server.URL+"/api/v1/decisions", "typesafe/jev-1.16", "key", false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Evaluate(t.Context(), Input{RecentTurns: []Turn{{ID: "t", UserMessage: "Which option?", AssistantFinal: "Please choose."}}})
	if err != nil || result.Outcome != "NEEDS_INPUT" || result.Model != "typesafe/jev-1.16" || result.Confidence != .92 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if _, err := NewOpenRouter("typesafe/jev-1.16", ""); err == nil {
		t.Fatal("OpenRouter client accepted empty API key")
	}
}

func TestOpenAICompatibleStructuredDecision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer local-secret" {
			t.Errorf("unexpected request path/auth: %s", r.URL.Path)
		}
		var payload struct {
			Model     string `json:"model"`
			MaxTokens int    `json:"max_tokens"`
			Messages  []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			ResponseFormat struct {
				Type       string `json:"type"`
				JSONSchema struct {
					Name   string `json:"name"`
					Schema struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"schema"`
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Model != "local" || payload.MaxTokens != 1024 ||
			payload.ResponseFormat.Type != "json_schema" ||
			payload.ResponseFormat.JSONSchema.Name != "decision" ||
			len(payload.ResponseFormat.JSONSchema.Schema.Properties) != 3 ||
			!strings.Contains(payload.Messages[0].Content, "/think") {
			t.Errorf("unexpected structured request: %+v", payload)
		}
		_, _ = fmt.Fprint(w, `{"model":"local-qwen","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"outcome\":\"NO_ACTION\",\"confidence\":0.8,\"reason\":\"Work continues without needing input.\"}","reasoning_content":"ignored"}}]}`)
	}))
	defer server.Close()

	evaluator, err := NewEvaluator(ProviderConfig{
		Provider: ProviderOpenAICompatible, BaseURL: server.URL + "/v1",
		Model: "local", APIKey: "local-secret", MaxTokens: 1024, ThinkingMode: "think",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := evaluator.Evaluate(t.Context(), Input{
		RecentTurns: []Turn{{ID: "turn-1", UserMessage: "Continue", AssistantFinal: "I am working on it."}},
	})
	if err != nil || result.Outcome != "NO_ACTION" || result.Confidence != .8 || result.Model != "local-qwen" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestOpenAICompatibleRejectsIncompleteAndInvalidDecision(t *testing.T) {
	for _, response := range []string{
		`{"model":"local","choices":[{"finish_reason":"length","message":{"content":"{}"}}]}`,
		`{"model":"local","choices":[{"finish_reason":"stop","message":{"content":"{\"outcome\":\"DONE\",\"confidence\":0.9,\"reason\":\"Finished\"}"}}]}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, response)
		}))
		client, err := NewOpenAICompatible(server.URL, "local", "", 1024, "auto")
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		_, err = client.Evaluate(t.Context(), Input{RecentTurns: []Turn{{ID: "t"}}})
		server.Close()
		if err == nil {
			t.Fatalf("invalid response accepted: %s", response)
		}
	}
	if _, err := NewOpenAICompatible("http://example.com/v1", "local", "", 1024, "auto"); err == nil {
		t.Fatal("insecure remote endpoint accepted")
	}
	if _, err := NewOpenAICompatible("http://127.0.0.1:8081/v1", "local", "", 1, "auto"); err == nil {
		t.Fatal("invalid token limit accepted")
	}
}
