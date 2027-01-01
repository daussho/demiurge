// Package opencode implements the OpenCode V2 session contract.
package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/google/uuid"
)

const SupportedVersion = "2.6.7"

var (
	ErrUnavailable = harness.ErrUnavailable
	ErrNotFound    = harness.ErrNotFound
	ErrVersion     = harness.ErrVersion
	ErrInvalidID   = harness.ErrInvalidID
	sessionID      = regexp.MustCompile(`^ses[a-zA-Z0-9_-]{1,200}$`)
)

type Client struct {
	base     string
	password string
	http     *http.Client
}

func (c *Client) NewSessionID() string {
	return "ses_" + strings.ReplaceAll(uuid.NewString(), "-", "")
}

// ViewerURL sends the single-use pairing code in the fragment and the session
// ID in the query, so OpenCode can authenticate and restore that session.
func (c *Client) ViewerURL(ctx context.Context, id string) (string, error) {
	if !sessionID.MatchString(id) {
		return "", ErrInvalidID
	}
	if _, err := c.GetSession(ctx, id); err != nil {
		return "", err
	}
	var pair struct {
		Code string `json:"code"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/pair", nil, &pair); err != nil {
		return "", err
	}
	if pair.Code == "" || len(pair.Code) > 256 || strings.ContainsAny(pair.Code, "/?#") {
		return "", fmt.Errorf("%w: invalid pairing response", ErrUnavailable)
	}
	return c.base + "/?session=" + url.QueryEscape(id) + "#pair=" + url.QueryEscape(pair.Code), nil
}

type sessionData struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
}

// New accepts loopback URLs only; remote OpenCode access is not supported yet.
func New(base, password string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u == nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != "" && u.Path != "/" || u.Port() == "" {
		return nil, fmt.Errorf("%w: expected a loopback http URL with port", ErrUnavailable)
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("%w: expected a loopback IP address", ErrUnavailable)
	}
	return &Client{
		base:     strings.TrimSuffix(base, "/"),
		password: password,
		http: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) call(ctx context.Context, method, path string, payload, result any) error {
	var body io.Reader
	if payload != nil {
		content, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(content)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.password != "" {
		req.SetBasicAuth("opencode", c.password)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: request failed", ErrUnavailable)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("%w: HTTP %d", ErrUnavailable, response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(result); err != nil {
		return fmt.Errorf("%w: invalid response", ErrUnavailable)
	}
	return nil
}

// Verify refuses unsupported upstream versions before session mutations.
func (c *Client) Verify(ctx context.Context) error {
	var info struct {
		Version string `json:"version"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/info", nil, &info); err != nil {
		return err
	}
	if info.Version != SupportedVersion {
		return fmt.Errorf("%w: expected %s", ErrVersion, SupportedVersion)
	}
	return nil
}

func validateSession(id string, session sessionData) error {
	if !sessionID.MatchString(id) || session.ID != id || session.Location.Directory == "" {
		return fmt.Errorf("%w: invalid session response", ErrUnavailable)
	}
	return nil
}

func (c *Client) GetSession(ctx context.Context, id string) (harness.Session, error) {
	if !sessionID.MatchString(id) {
		return harness.Session{}, ErrInvalidID
	}
	var envelope struct {
		Data sessionData `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/session/"+url.PathEscape(id), nil, &envelope); err != nil {
		return harness.Session{}, err
	}
	if err := validateSession(id, envelope.Data); err != nil {
		return harness.Session{}, err
	}
	return harness.Session{ID: envelope.Data.ID, Title: envelope.Data.Title, WorkingDirectory: envelope.Data.Location.Directory}, nil
}

// CreateSession uses a caller-provided durable ID so retries cannot create a
// second session after an ambiguous timeout. Callers must persist that ID
// before calling this method.
func (c *Client) CreateSession(ctx context.Context, id, title, directory string) (harness.Session, error) {
	if !sessionID.MatchString(id) || title == "" || directory == "" {
		return harness.Session{}, errors.New("session ID, title and directory are required")
	}
	payload := struct {
		ID       string            `json:"id"`
		Title    string            `json:"title"`
		Location map[string]string `json:"location"`
	}{id, title, map[string]string{"directory": directory}}
	var envelope struct {
		Data sessionData `json:"data"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/session", payload, &envelope); err != nil {
		return harness.Session{}, err
	}
	if err := validateSession(id, envelope.Data); err != nil {
		return harness.Session{}, err
	}
	return harness.Session{ID: envelope.Data.ID, Title: envelope.Data.Title, WorkingDirectory: envelope.Data.Location.Directory}, nil
}
