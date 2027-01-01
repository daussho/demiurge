package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/monitor"
	"github.com/daussho/demiurge/internal/store"
	"github.com/go-chi/chi/v5"
)

func (a *api) harnesses(w http.ResponseWriter, r *http.Request) {
	adapters := append([]harness.Adapter{}, a.adapters...)
	write(w, http.StatusOK, adapters)
}

func (a *api) adapter(kind, instance string) (harness.Adapter, error) {
	var found []harness.Adapter
	for _, candidate := range a.adapters {
		if (kind == "" || candidate.Type == kind) && (instance == "" || candidate.InstanceKey == instance) {
			found = append(found, candidate)
		}
	}
	if len(found) != 1 {
		return harness.Adapter{}, fmt.Errorf("%w: choose an available harness and instance", store.ErrInvalid)
	}
	return found[0], nil
}

func (a *api) sessions(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	if ok {
		result, err := a.store.Sessions(r.Context(), id)
		type observedSession struct {
			store.Session
			monitor.Status
		}
		observed := make([]observedSession, 0, len(result))
		for _, session := range result {
			status := monitor.Status{Runtime: "UNKNOWN"}
			if a.monitor != nil && session.State == "BOUND" {
				status = a.monitor.Status(session)
			}
			observed = append(observed, observedSession{Session: session, Status: status})
		}
		respond(w, http.StatusOK, observed, err)
	}
}

func (a *api) boardSessionStatuses(w http.ResponseWriter, r *http.Request) {
	sessions, err := a.store.BoundSessions(r.Context())
	type item struct {
		TaskID    int64 `json:"task_id"`
		SessionID int64 `json:"session_id"`
		monitor.Status
	}
	result := make([]item, 0, len(sessions))
	for _, session := range sessions {
		status := monitor.Status{Runtime: "UNKNOWN"}
		if a.monitor != nil {
			status = a.monitor.Status(session)
		}
		result = append(result, item{TaskID: session.TaskID, SessionID: session.ID, Status: status})
	}
	respond(w, http.StatusOK, result, err)
}

func (a *api) sessionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, harness.ErrNotFound):
		write(w, http.StatusNotFound, map[string]string{"error": "harness session not found"})
	case errors.Is(err, harness.ErrUnavailable), errors.Is(err, harness.ErrVersion):
		write(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
	case errors.Is(err, harness.ErrInvalidID):
		write(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		respond(w, 0, nil, err)
	}
}

func (a *api) startTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	if !ok {
		return
	}
	var input struct {
		HarnessType string `json:"harness_type"`
		InstanceKey string `json:"instance_key"`
	}
	if r.ContentLength != 0 && !decode(w, r, &input) {
		return
	}
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	ctx := r.Context()
	task, err := a.store.Task(ctx, id)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if task.Lifecycle != "TODO" && task.Lifecycle != "IN_PROGRESS" && task.Lifecycle != "ON_HOLD" {
		respond(w, 0, nil, fmt.Errorf("%w: start requires TODO, IN_PROGRESS or ON_HOLD", store.ErrInvalid))
		return
	}
	existing, err := a.store.Sessions(ctx, id)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	// Multiple sessions have no primary; let the user choose.
	if len(existing) > 1 {
		write(w, http.StatusConflict, map[string]string{"error": "multiple sessions linked; select one"})
		return
	}
	if task.Lifecycle == "ON_HOLD" && len(existing) == 0 {
		respond(w, 0, nil, fmt.Errorf("%w: resume a task without a session using the lifecycle control", store.ErrInvalid))
		return
	}
	var adapter harness.Adapter
	if len(existing) == 1 {
		adapter, err = a.adapter(existing[0].HarnessType, existing[0].InstanceKey)
	} else {
		adapter, err = a.adapter(input.HarnessType, input.InstanceKey)
	}
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if err := adapter.Client.Verify(ctx); err != nil {
		a.sessionError(w, err)
		return
	}
	workspace, err := a.store.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	reserved, err := a.store.ReserveSession(ctx, id, adapter.Type, adapter.InstanceKey, adapter.Client.NewSessionID(), workspace.RootDir, true, "")
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	var remote harness.Session
	if reserved.State == "BOUND" {
		remote, err = adapter.Client.GetSession(ctx, reserved.ExternalID)
	} else {
		remote, err = adapter.Client.CreateSession(ctx, reserved.ExternalID, task.Title, reserved.WorkingDirectory)
	}
	if err != nil {
		a.sessionError(w, err)
		return
	}
	reserved.WorkingDirectory = remote.WorkingDirectory
	result, err := a.store.ConfirmSession(ctx, reserved, true)
	a.changed(w, http.StatusOK, result, err)
}

func (a *api) bindSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	var input struct {
		SessionID   string `json:"session_id"`
		HarnessType string `json:"harness_type"`
		InstanceKey string `json:"instance_key"`
	}
	if !ok || !decode(w, r, &input) {
		return
	}
	if r.Header.Get("Authorization") != "" && (input.SessionID == "" || input.HarnessType == "" || input.InstanceKey == "") {
		respond(w, 0, nil, fmt.Errorf("%w: explicit session, harness and instance are required", store.ErrInvalid))
		return
	}
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	adapter, err := a.adapter(input.HarnessType, input.InstanceKey)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	ctx := r.Context()
	if err := adapter.Client.Verify(ctx); err != nil {
		a.sessionError(w, err)
		return
	}
	remote, err := adapter.Client.GetSession(ctx, input.SessionID)
	if err != nil {
		a.sessionError(w, err)
		return
	}
	session, err := a.store.ReserveSession(ctx, id, adapter.Type, adapter.InstanceKey, remote.ID, remote.WorkingDirectory, false, "")
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	session, err = a.store.ConfirmSession(ctx, session, false)
	a.changed(w, http.StatusCreated, session, err)
}

func (a *api) newSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	var input struct {
		HarnessType string `json:"harness_type"`
		InstanceKey string `json:"instance_key"`
		RequestKey  string `json:"request_key"`
	}
	if !ok || !decode(w, r, &input) {
		return
	}
	if input.HarnessType == "" || input.InstanceKey == "" || len(input.RequestKey) < 16 || len(input.RequestKey) > 100 || strings.TrimSpace(input.RequestKey) != input.RequestKey {
		respond(w, 0, nil, fmt.Errorf("%w: harness, instance and unique request key are required", store.ErrInvalid))
		return
	}
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	adapter, err := a.adapter(input.HarnessType, input.InstanceKey)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	ctx := r.Context()
	task, err := a.store.Task(ctx, id)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	workspace, err := a.store.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if err := adapter.Client.Verify(ctx); err != nil {
		a.sessionError(w, err)
		return
	}
	session, err := a.store.ReserveSession(ctx, id, adapter.Type, adapter.InstanceKey, adapter.Client.NewSessionID(), workspace.RootDir, false, input.RequestKey)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	a.completeSession(w, r, session, adapter)
}

func (a *api) retrySession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	if !ok {
		return
	}
	sessionID, ok := parseID(w, chi.URLParam(r, "sessionID"), false)
	if !ok {
		return
	}
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	session, err := a.store.Session(r.Context(), id, sessionID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	adapter, err := a.adapter(session.HarnessType, session.InstanceKey)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if err := adapter.Client.Verify(r.Context()); err != nil {
		a.sessionError(w, err)
		return
	}
	a.completeSession(w, r, session, adapter)
}

func (a *api) sessionViewer(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseID(w, chi.URLParam(r, "id"), false)
	if !ok {
		return
	}
	sessionID, ok := parseID(w, chi.URLParam(r, "sessionID"), false)
	if !ok {
		return
	}
	session, err := a.store.Session(r.Context(), taskID, sessionID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if session.State != "BOUND" {
		respond(w, 0, nil, fmt.Errorf("%w: session is not bound", store.ErrInvalid))
		return
	}
	adapter, err := a.adapter(session.HarnessType, session.InstanceKey)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	viewer, ok := adapter.Client.(harness.Viewer)
	if !ok {
		write(w, http.StatusNotImplemented, map[string]string{"error": "harness viewer is unavailable"})
		return
	}
	address, err := viewer.ViewerURL(r.Context(), session.ExternalID)
	if err != nil {
		a.sessionError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, map[string]string{"url": address})
}

func (a *api) retryDecision(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseID(w, chi.URLParam(r, "id"), false)
	if !ok {
		return
	}
	sessionID, ok := parseID(w, chi.URLParam(r, "sessionID"), false)
	if !ok {
		return
	}
	session, err := a.store.Session(r.Context(), taskID, sessionID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if session.State != "BOUND" || a.monitor == nil || !a.monitor.Retry(session) {
		write(w, http.StatusConflict, map[string]string{"error": "decision evaluation is unavailable; session must be monitored and idle with no pending input"})
		return
	}
	a.broadcast()
	write(w, http.StatusAccepted, map[string]string{"status": "scheduled"})
}

func (a *api) completeSession(w http.ResponseWriter, r *http.Request, session store.Session, adapter harness.Adapter) {
	ctx := r.Context()
	task, err := a.store.Task(ctx, session.TaskID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	var remote harness.Session
	if session.State == "BOUND" {
		remote, err = adapter.Client.GetSession(ctx, session.ExternalID)
	} else {
		remote, err = adapter.Client.CreateSession(ctx, session.ExternalID, task.Title, session.WorkingDirectory)
	}
	if err != nil {
		a.sessionError(w, err)
		return
	}
	session.WorkingDirectory = remote.WorkingDirectory
	session, err = a.store.ConfirmSession(ctx, session, false)
	a.changed(w, http.StatusOK, session, err)
}
