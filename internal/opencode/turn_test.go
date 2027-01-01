package opencode

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecentTurns(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantError  bool
	}{
		{"complete", `{"data":[{"id":"m2","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"reasoning","text":"secret"},{"type":"text","text":"Ready"},{"type":"tool","text":"tool output"}]},{"id":"m1","type":"user","text":"Implement it"}]}`, false},
		{"new user", `{"data":[{"id":"m3","type":"user","text":"new"},{"id":"m2","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"text","text":"old"}]}]}`, true},
		{"incomplete", `{"data":[{"id":"m2","type":"assistant","finish":"tool-calls","content":[{"type":"text","text":"working"}]},{"id":"m1","type":"user","text":"Implement it"}]}`, true},
		{"no user", `{"data":[{"id":"m2","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"text","text":"Ready"}]}]}`, true},
		{"three recent", `{"data":[{"id":"a3","type":"assistant","finish":"stop","time":{"completed":3},"content":[{"type":"text","text":"newest"}]},{"id":"u3","type":"user","text":"question 3"},{"id":"a2","type":"assistant","finish":"stop","time":{"completed":2},"content":[{"type":"text","text":"middle"}]},{"id":"u2","type":"user","text":"question 2"},{"id":"a1","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"text","text":"oldest"}]},{"id":"u1","type":"user","text":"question 1"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/session/ses_test/message" || r.URL.Query().Get("order") != "desc" {
					t.Errorf("unexpected request %s", r.URL.String())
				}
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			turns, err := client.RecentTurns(t.Context(), "ses_test", 3)
			if (err != nil) != tc.wantError {
				t.Fatalf("turns=%+v err=%v", turns, err)
			}
			if !tc.wantError {
				if tc.name == "three recent" {
					if len(turns) != 3 || turns[0].ID != "a3" || turns[2].ID != "a1" {
						t.Fatalf("unexpected turns %+v", turns)
					}
				} else if len(turns) != 1 || turns[0].ID != "m2" || turns[0].AssistantFinal != "Ready" || turns[0].UserMessage != "Implement it" {
					t.Fatalf("unexpected turns %+v", turns)
				}
			}
		})
	}
}
