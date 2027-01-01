package httpapi

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
	"github.com/go-chi/chi/v5"
)

func (a *api) sessions(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	if ok {
		result, err := a.store.Sessions(r.Context(), id)
		respond(w, http.StatusOK, result, err)
	}
}

func (a *api) sessionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, harness.ErrNotFound):
		write(w, http.StatusNotFound, map[string]string{"error": "OpenCode session not found"})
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
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	if a.code == nil {
		write(w, http.StatusServiceUnavailable, map[string]string{"error": "OpenCode is not configured"})
		return
	}
	ctx := r.Context()
	task, err := a.store.Task(ctx, id)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if task.Lifecycle != "TODO" && task.Lifecycle != "IN_PROGRESS" {
		respond(w, 0, nil, fmt.Errorf("%w: start requires TODO or IN_PROGRESS", store.ErrInvalid))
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
	if err := a.code.Verify(ctx); err != nil {
		a.sessionError(w, err)
		return
	}
	workspace, err := a.store.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	reserved, err := a.store.ReserveSession(ctx, id, a.instanceKey, a.code.NewSessionID(), workspace.RootDir, true)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if reserved.InstanceKey != a.instanceKey {
		write(w, http.StatusConflict, map[string]string{"error": "session belongs to a different OpenCode server"})
		return
	}
	var remote harness.Session
	if reserved.State == "BOUND" {
		remote, err = a.code.GetSession(ctx, reserved.ExternalID)
	} else {
		remote, err = a.code.CreateSession(ctx, reserved.ExternalID, task.Title, reserved.WorkingDirectory)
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
		SessionID string `json:"session_id"`
	}
	if !ok || !decode(w, r, &input) {
		return
	}
	a.sessionMu.Lock()
	defer a.sessionMu.Unlock()
	if a.code == nil {
		write(w, http.StatusServiceUnavailable, map[string]string{"error": "OpenCode is not configured"})
		return
	}
	ctx := r.Context()
	if err := a.code.Verify(ctx); err != nil {
		a.sessionError(w, err)
		return
	}
	remote, err := a.code.GetSession(ctx, input.SessionID)
	if err != nil {
		a.sessionError(w, err)
		return
	}
	session, err := a.store.ReserveSession(ctx, id, a.instanceKey, remote.ID, remote.WorkingDirectory, false)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	session, err = a.store.ConfirmSession(ctx, session, false)
	a.changed(w, http.StatusCreated, session, err)
}
