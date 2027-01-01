package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/daussho/demiurge/internal/config"
)

// agentCLI is deliberately limited to agent-scoped operations; lifecycle
// changes are user-owned and are not offered by this client.
func agentCLI(ctx context.Context, args []string) error {
	dir, err := config.DataDir()
	if err != nil {
		return err
	}
	token, err := config.ReadAgentCredential(dir)
	if err != nil {
		return err
	}
	return runAgentCLI(ctx, args, "http://"+config.Address, token, os.Stdout)
}

func runAgentCLI(ctx context.Context, args []string, base, token string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New("usage: demiurge workspace list | harness list | task list|get|create|update|bind-session [flags]")
	}
	flags := flag.NewFlagSet(args[0]+" "+args[1], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.Int64("id", 0, "task ID")
	workspace := flags.Int64("workspace", 0, "workspace ID")
	title := flags.String("title", "", "task title")
	description := flags.String("description", "", "task description")
	kind := flags.String("harness", "", "harness type")
	instance := flags.String("instance", "", "harness instance")
	session := flags.String("session-id", "", "external session ID")
	jsonOutput := flags.Bool("json", false, "JSON output (default)")
	if err := flags.Parse(args[2:]); err != nil || len(flags.Args()) != 0 {
		return errors.New("invalid command flags")
	}
	_ = jsonOutput
	provided := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { provided[f.Name] = true })
	method, path := "", ""
	var payload any
	switch args[0] + " " + args[1] {
	case "workspace list":
		method, path = "GET", "/workspaces"
	case "harness list":
		method, path = "GET", "/harnesses"
	case "task list":
		method, path = "GET", "/tasks"
		if *workspace > 0 {
			path += "?workspace_id=" + strconv.FormatInt(*workspace, 10)
		}
	case "task get":
		if *id <= 0 {
			return errors.New("--id is required")
		}
		method, path = "GET", "/tasks/"+strconv.FormatInt(*id, 10)
	case "task create":
		if *workspace <= 0 || strings.TrimSpace(*title) == "" {
			return errors.New("--workspace and --title are required")
		}
		method, path = "POST", "/tasks"
		payload = map[string]any{"workspace_id": *workspace, "title": *title, "description": *description}
	case "task update":
		if *id <= 0 || !provided["title"] && !provided["description"] {
			return errors.New("--id and at least one of --title or --description are required")
		}
		values := map[string]any{}
		if provided["title"] {
			values["title"] = *title
		}
		if provided["description"] {
			values["description"] = *description
		}
		method, path, payload = "PATCH", "/tasks/"+strconv.FormatInt(*id, 10), values
	case "task bind-session":
		if *id <= 0 || *kind == "" || *instance == "" || *session == "" {
			return errors.New("--id, --harness, --instance and --session-id are required")
		}
		method, path = "POST", "/tasks/"+strconv.FormatInt(*id, 10)+"/sessions"
		payload = map[string]string{"harness_type": *kind, "instance_key": *instance, "session_id": *session}
	default:
		return errors.New("unknown agent command")
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	address, err := url.Parse(base + "/api/v1" + path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("daemon request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("daemon returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	_, err = out.Write(data)
	return err
}
