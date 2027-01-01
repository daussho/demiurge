package opencode

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/daussho/demiurge/internal/harness"
)

// RecentTurns reads completed turns newest-first, excluding reasoning and tool
// output. Missing or incomplete latest turns are never treated as results.
func (c *Client) RecentTurns(ctx context.Context, id string, limit int) ([]harness.Turn, error) {
	if !sessionID.MatchString(id) {
		return nil, ErrInvalidID
	}
	if limit < 1 || limit > 5 {
		return nil, fmt.Errorf("%w: turn limit must be 1-5", ErrUnavailable)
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
		return nil, err
	}
	var turns []harness.Turn
	var turn *harness.Turn
	for _, msg := range result.Data {
		switch msg.Type {
		case "assistant":
			if turn != nil {
				continue
			}
			if msg.ID == "" || msg.Time.Completed == nil || msg.Finish != "stop" {
				if len(turns) == 0 {
					return nil, fmt.Errorf("%w: latest assistant message is incomplete", ErrUnavailable)
				}
				continue
			}
			var parts []string
			for _, part := range msg.Content {
				if part.Type == "text" {
					parts = append(parts, part.Text)
				}
			}
			text := strings.Join(parts, "\n")
			if strings.TrimSpace(text) == "" {
				if len(turns) == 0 {
					return nil, fmt.Errorf("%w: latest assistant message has no text", ErrUnavailable)
				}
				continue
			}
			turn = &harness.Turn{ID: msg.ID, AssistantFinal: text}
		case "user":
			if turn == nil {
				if len(turns) == 0 {
					return nil, fmt.Errorf("%w: latest user message has no completed response", ErrUnavailable)
				}
				continue
			}
			turn.UserMessage = msg.Text
			turns = append(turns, *turn)
			turn = nil
			if len(turns) == limit {
				return turns, nil
			}
		}
	}
	if len(turns) == 0 {
		return nil, fmt.Errorf("%w: no complete recent turn", ErrUnavailable)
	}
	return turns, nil
}
