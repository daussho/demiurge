package opencode

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/daussho/demiurge/internal/harness"
)

// LatestTurn reads a bounded page of newest messages, excluding reasoning and
// tool output. Missing or incomplete turns are never treated as results.
func (c *Client) LatestTurn(ctx context.Context, id string) (harness.Turn, error) {
	if !sessionID.MatchString(id) {
		return harness.Turn{}, ErrInvalidID
	}
	var result struct {
		Data []struct {
			ID     string `json:"id"`
			Type   string `json:"type"`
			Text   string `json:"text"`
			Finish string `json:"finish"`
			Time   struct {
				Completed *float64 `json:"completed"`
			} `json:"time"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"data"`
	}
	path := "/api/session/" + url.PathEscape(id) + "/message?limit=100&order=desc"
	if err := c.call(ctx, http.MethodGet, path, nil, &result); err != nil {
		return harness.Turn{}, err
	}
	var turn harness.Turn
	for _, msg := range result.Data {
		switch msg.Type {
		case "assistant":
			if turn.ID != "" {
				continue
			}
			if msg.ID == "" || msg.Time.Completed == nil || msg.Finish != "stop" {
				return harness.Turn{}, fmt.Errorf("%w: latest assistant message is incomplete", ErrUnavailable)
			}
			var parts []string
			for _, part := range msg.Content {
				if part.Type == "text" {
					parts = append(parts, part.Text)
				}
			}
			turn.ID = msg.ID
			turn.AssistantFinal = strings.Join(parts, "\n")
			if strings.TrimSpace(turn.AssistantFinal) == "" {
				return harness.Turn{}, fmt.Errorf("%w: latest assistant message has no text", ErrUnavailable)
			}
		case "user":
			if turn.ID == "" {
				return harness.Turn{}, fmt.Errorf("%w: latest user message has no completed response", ErrUnavailable)
			}
			turn.UserMessage = msg.Text
			return turn, nil
		}
	}
	return harness.Turn{}, fmt.Errorf("%w: no complete recent turn", ErrUnavailable)
}
