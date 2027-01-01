package httpapi

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/daussho/demiurge/internal/decision"
	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/monitor"
	"github.com/daussho/demiurge/internal/store"
	"github.com/go-chi/chi/v5"
)

type api struct {
	store     *store.Store
	mu        sync.Mutex
	feeds     map[chan struct{}]struct{}
	sessionMu sync.Mutex
	adapters  []harness.Adapter
	monitor   *monitor.Manager
}

// Options configures the HTTP API. Store, Authority and SPA are required.
// A nil MonitorContext disables monitoring; otherwise cancellation stops it.
type Options struct {
	Store             *store.Store
	Authority         string
	SPA               http.Handler
	Adapters          []harness.Adapter
	AgentCredential   string
	MonitorContext    context.Context
	DecisionEvaluator decision.Evaluator
	DecisionDebounce  time.Duration
}

func New(options Options) http.Handler {
	a := &api{store: options.Store, feeds: make(map[chan struct{}]struct{}), adapters: append([]harness.Adapter(nil), options.Adapters...)}
	if options.MonitorContext != nil {
		a.monitor = monitor.New(options.Store, options.Adapters, a.broadcast, monitor.DecisionConfig{
			Evaluator: options.DecisionEvaluator, Debounce: options.DecisionDebounce,
		})
		a.monitor.Start(options.MonitorContext)
	}
	r := chi.NewRouter()
	r.Use(localOnly(options.Authority))
	r.Use(agentAccess(options.AgentCredential))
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
		r.Post("/tasks/{id}/sessions/new", a.newSession)
		r.Post("/tasks/{id}/sessions/{sessionID}/decision/retry", a.retryDecision)
		r.Post("/tasks/{id}/sessions/{sessionID}/retry", a.retrySession)
		r.Post("/tasks/{id}/sessions/{sessionID}/viewer", a.sessionViewer)
		r.Get("/harnesses", a.harnesses)
		r.Get("/board/events", a.events)
		r.Get("/board/session-statuses", a.boardSessionStatuses)
	})
	r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || (len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/") {
			http.NotFound(w, r)
			return
		}
		options.SPA.ServeHTTP(w, r)
	})
	return r
}

var agentTaskPath = regexp.MustCompile(`^/api/v1/tasks/[1-9][0-9]*$`)
var agentTaskSubpath = regexp.MustCompile(`^/api/v1/tasks/[1-9][0-9]*/(sessions|activities)$`)

func agentAccess(credential string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			if auth == "" {
				next.ServeHTTP(w, r)
				return
			}
			token := strings.TrimPrefix(auth, "Bearer ")
			if credential == "" || token == auth || subtle.ConstantTimeCompare([]byte(token), []byte(credential)) != 1 {
				write(w, http.StatusUnauthorized, map[string]string{"error": "invalid agent credential"})
				return
			}
			path := r.URL.Path
			allowed := r.Method == http.MethodGet && (path == "/api/v1/workspaces" || path == "/api/v1/projects" || path == "/api/v1/harnesses" || path == "/api/v1/tasks" || agentTaskPath.MatchString(path) || agentTaskSubpath.MatchString(path)) ||
				r.Method == http.MethodPost && (path == "/api/v1/tasks" || agentTaskSubpath.MatchString(path) && strings.HasSuffix(path, "/sessions")) ||
				r.Method == http.MethodPatch && agentTaskPath.MatchString(path)
			if !allowed {
				write(w, http.StatusForbidden, map[string]string{"error": "agent credential cannot perform this action"})
				return
			}
			next.ServeHTTP(w, r.WithContext(store.WithAgentActor(r.Context())))
		})
	}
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
		a.broadcast()
		if a.monitor != nil {
			a.monitor.Refresh()
		}
	}
	respond(w, status, value, err)
}

func (a *api) broadcast() {
	a.mu.Lock()
	for feed := range a.feeds {
		select {
		case feed <- struct{}{}:
		default:
		}
	}
	a.mu.Unlock()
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
		if r.Header.Get("Authorization") != "" && input.Lifecycle != nil {
			write(w, http.StatusForbidden, map[string]string{"error": "agent cannot change task lifecycle"})
			return
		}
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
