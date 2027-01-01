package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
	"github.com/go-chi/chi/v5"
)

type api struct {
	store       *store.Store
	mu          sync.Mutex
	feeds       map[chan struct{}]struct{}
	sessionMu   sync.Mutex
	code        harness.Sessions
	instanceKey string
}

func New(db *store.Store, authority string, spa http.Handler) http.Handler {
	return NewWithHarness(db, authority, spa, nil, "")
}

func NewWithHarness(db *store.Store, authority string, spa http.Handler, code harness.Sessions, instanceKey string) http.Handler {
	a := &api{store: db, feeds: make(map[chan struct{}]struct{}), code: code, instanceKey: instanceKey}
	r := chi.NewRouter()
	r.Use(localOnly(authority))
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/workspaces", a.workspaces)
		r.Post("/workspaces", a.createWorkspace)
		r.Patch("/workspaces/{id}", a.renameWorkspace)
		r.Get("/projects", a.projects)
		r.Post("/projects", a.createProject)
		r.Get("/tasks", a.tasks)
		r.Post("/tasks", a.createTask)
		r.Get("/tasks/{id}", a.task)
		r.Patch("/tasks/{id}", a.updateTask)
		r.Get("/tasks/{id}/activities", a.activities)
		r.Get("/tasks/{id}/sessions", a.sessions)
		r.Post("/tasks/{id}/start", a.startTask)
		r.Post("/tasks/{id}/sessions", a.bindSession)
		r.Get("/board/events", a.events)
	})
	r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || (len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/") {
			http.NotFound(w, r)
			return
		}
		spa.ServeHTTP(w, r)
	})
	return r
}

func localOnly(authority string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.Header().Set("X-Frame-Options", "DENY")
			origin := r.Header.Get("Origin")
			if r.Host != authority || (origin != "" && origin != "http://"+authority) ||
				r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				write(w, http.StatusForbidden, map[string]string{"error": "request is not same-origin"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func respond(w http.ResponseWriter, status int, value any, err error) {
	switch {
	case err == nil:
		write(w, status, value)
	case errors.Is(err, sql.ErrNoRows):
		write(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case errors.Is(err, store.ErrInvalid):
		write(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, store.ErrConflict):
		write(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		write(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
	}
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		write(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected application/json"})
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		write(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload"})
		return false
	}
	return true
}

func parseID(w http.ResponseWriter, raw string, optional bool) (int64, bool) {
	if raw == "" && optional {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		write(w, http.StatusBadRequest, map[string]string{"error": "invalid ID"})
		return 0, false
	}
	return id, true
}

func (a *api) changed(w http.ResponseWriter, status int, value any, err error) {
	if err == nil {
		a.mu.Lock()
		for feed := range a.feeds {
			select {
			case feed <- struct{}{}:
			default:
			}
		}
		a.mu.Unlock()
	}
	respond(w, status, value, err)
}

func (a *api) workspaces(w http.ResponseWriter, r *http.Request) {
	result, err := a.store.Workspaces(r.Context())
	respond(w, http.StatusOK, result, err)
}

func (a *api) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var input store.Workspace
	if decode(w, r, &input) {
		result, err := a.store.CreateWorkspace(r.Context(), input)
		a.changed(w, http.StatusCreated, result, err)
	}
}

func (a *api) renameWorkspace(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	var input struct {
		Name string `json:"name"`
	}
	if ok && decode(w, r, &input) {
		result, err := a.store.RenameWorkspace(r.Context(), id, input.Name)
		a.changed(w, http.StatusOK, result, err)
	}
}

func (a *api) projects(w http.ResponseWriter, r *http.Request) {
	workspace, ok := parseID(w, r.URL.Query().Get("workspace_id"), true)
	if ok {
		result, err := a.store.Projects(r.Context(), workspace)
		respond(w, http.StatusOK, result, err)
	}
}

func (a *api) createProject(w http.ResponseWriter, r *http.Request) {
	var input store.Project
	if decode(w, r, &input) {
		result, err := a.store.CreateProject(r.Context(), input)
		a.changed(w, http.StatusCreated, result, err)
	}
}

func (a *api) tasks(w http.ResponseWriter, r *http.Request) {
	workspace, ok := parseID(w, r.URL.Query().Get("workspace_id"), true)
	if !ok {
		return
	}
	project, ok := parseID(w, r.URL.Query().Get("project_id"), true)
	if ok {
		result, err := a.store.Tasks(r.Context(), workspace, project)
		respond(w, http.StatusOK, result, err)
	}
}

func (a *api) createTask(w http.ResponseWriter, r *http.Request) {
	var input store.Task
	if decode(w, r, &input) {
		result, err := a.store.CreateTask(r.Context(), input)
		a.changed(w, http.StatusCreated, result, err)
	}
}

func (a *api) task(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	if ok {
		result, err := a.store.Task(r.Context(), id)
		respond(w, http.StatusOK, result, err)
	}
}

func (a *api) updateTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	var input store.TaskPatch
	if ok && decode(w, r, &input) {
		result, err := a.store.UpdateTask(r.Context(), id, input)
		a.changed(w, http.StatusOK, result, err)
	}
}

func (a *api) activities(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, chi.URLParam(r, "id"), false)
	if ok {
		result, err := a.store.Activities(r.Context(), id)
		respond(w, http.StatusOK, result, err)
	}
}

func (a *api) events(w http.ResponseWriter, r *http.Request) {
	feed := make(chan struct{}, 1)
	a.mu.Lock()
	a.feeds[feed] = struct{}{}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.feeds, feed)
		a.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	controller := http.NewResponseController(w)
	send := func(message string) error {
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := fmt.Fprint(w, message); err != nil {
			return err
		}
		return controller.Flush()
	}
	if send("event: ready\ndata: {}\n\n") != nil {
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		var message string
		select {
		case <-r.Context().Done():
			return
		case <-feed:
			message = "event: changed\ndata: {}\n\n"
		case <-ticker.C:
			message = ": heartbeat\n\n"
		}
		if send(message) != nil {
			return
		}
	}
}
