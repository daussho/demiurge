package opencode

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLatestTurn(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantError  bool
	}{
		{"complete", `{"data":[{"id":"m2","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"reasoning","text":"secret"},{"type":"text","text":"Ready"},{"type":"tool","text":"tool output"}]},{"id":"m1","type":"user","text":"Implement it"}]}`, false},
		{"new user", `{"data":[{"id":"m3","type":"user","text":"new"},{"id":"m2","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"text","text":"old"}]}]}`, true},
		{"incomplete", `{"data":[{"id":"m2","type":"assistant","finish":"tool-calls","content":[{"type":"text","text":"working"}]},{"id":"m1","type":"user","text":"Implement it"}]}`, true},
		{"no user", `{"data":[{"id":"m2","type":"assistant","finish":"stop","time":{"completed":1},"content":[{"type":"text","text":"Ready"}]}]}`, true},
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
			turn, err := client.LatestTurn(t.Context(), "ses_test")
			if (err != nil) != tc.wantError {
				t.Fatalf("turn=%+v err=%v", turn, err)
			}
			if !tc.wantError && (turn.ID != "m2" || turn.AssistantFinal != "Ready" || turn.UserMessage != "Implement it") {
				t.Fatalf("unexpected turn %+v", turn)
			}
		})
	}
}
