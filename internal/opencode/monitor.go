package opencode

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/daussho/demiurge/internal/harness"
)

// Snapshot obtains runtime and pending explicit requests for a session.
func (c *Client) Snapshot(ctx context.Context, id string) (harness.Snapshot, error) {
	if !sessionID.MatchString(id) {
		return harness.Snapshot{}, ErrInvalidID
	}
	if _, err := c.GetSession(ctx, id); err != nil {
		return harness.Snapshot{}, err
	}
	var active struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/session/active", nil, &active); err != nil {
		return harness.Snapshot{}, err
	}
	if active.Data == nil {
		return harness.Snapshot{}, fmt.Errorf("%w: invalid active sessions", ErrUnavailable)
	}
	snapshot := harness.Snapshot{Runtime: "IDLE"}
	if _, ok := active.Data[id]; ok {
		snapshot.Runtime = "RUNNING"
	}
	for _, item := range []struct {
		path   string
		target *[]string
	}{{"/permission", &snapshot.Permissions}, {"/form", &snapshot.Forms}} {
		var result struct {
			Data []struct {
				ID        string `json:"id"`
				SessionID string `json:"sessionID"`
			} `json:"data"`
		}
		if err := c.call(ctx, http.MethodGet, "/api/session/"+url.PathEscape(id)+item.path, nil, &result); err != nil {
			return harness.Snapshot{}, err
		}
		if result.Data == nil {
			return harness.Snapshot{}, fmt.Errorf("%w: invalid pending requests", ErrUnavailable)
		}
		for _, request := range result.Data {
			if request.SessionID != id || request.ID == "" {
				return harness.Snapshot{}, fmt.Errorf("%w: invalid pending request", ErrUnavailable)
			}
			*item.target = append(*item.target, request.ID)
		}
	}
	return snapshot, nil
}

// Stream delivers normalized events until the connection ends. The connected
// callback runs only after successful HTTP subscription; it must return promptly.
func (c *Client) Stream(ctx context.Context, connected func() error, observe func(harness.Observation)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/event", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.password != "" {
		req.SetBasicAuth("opencode", c.password)
	}
	client := *c.http
	client.Timeout = 0
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: event connection failed", ErrUnavailable)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		return fmt.Errorf("%w: invalid event response", ErrUnavailable)
	}
	if err := connected(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var data []string
	dataSize := 0
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if len(data) > 0 {
				if observation, ok := parseObservation([]byte(strings.Join(data, "\n"))); ok {
					observe(observation)
				}
				data = nil
				dataSize = 0
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			part := strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
			dataSize += len(part) + 1
			if dataSize > 1<<20 {
				return fmt.Errorf("%w: event exceeds size limit", ErrUnavailable)
			}
			data = append(data, part)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return fmt.Errorf("%w: event stream closed", ErrUnavailable)
}

func parseObservation(raw []byte) (harness.Observation, bool) {
	var event struct {
		Type string `json:"type"`
		Data struct {
			SessionID string `json:"sessionID"`
			ID        string `json:"id"`
			RequestID string `json:"requestID"`
			Status    struct {
				Type string `json:"type"`
			} `json:"status"`
			Form struct {
				ID        string `json:"id"`
				SessionID string `json:"sessionID"`
			} `json:"form"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &event) != nil {
		return harness.Observation{}, false
	}
	o := harness.Observation{SessionID: event.Data.SessionID}
	switch event.Type {
	case "session.status":
		switch event.Data.Status.Type {
		case "busy", "retry":
			o.Runtime = "RUNNING"
		case "idle":
			o.Runtime = "IDLE"
		default:
			return o, false
		}
	case "session.execution.started":
		o.Runtime = "RUNNING"
	case "session.execution.succeeded", "session.execution.interrupted", "session.idle":
		o.Runtime = "IDLE"
	case "session.execution.failed":
		o.Runtime = "ERROR"
	case "permission.asked":
		o.Kind, o.RequestID = "PERMISSION", event.Data.ID
	case "permission.replied":
		o.Kind, o.RequestID, o.Resolved = "PERMISSION", event.Data.RequestID, true
	case "form.created":
		o.Kind, o.RequestID, o.SessionID = "FORM", event.Data.Form.ID, event.Data.Form.SessionID
	case "form.replied", "form.cancelled":
		o.Kind, o.RequestID, o.Resolved = "FORM", event.Data.ID, true
	default:
		return o, false
	}
	if !sessionID.MatchString(o.SessionID) || o.Kind != "" && o.RequestID == "" {
		return harness.Observation{}, false
	}
	return o, true
}
