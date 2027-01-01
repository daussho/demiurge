// Package monitor maintains volatile observations without owning task lifecycle.
package monitor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/daussho/demiurge/internal/decision"
	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
)

type bindings interface {
	BoundSessions(context.Context) ([]store.Session, error)
	SyncAttention(context.Context, int64, []string, []string) error
}

type decisionStore interface {
	DecisionTask(context.Context, int64) (store.Task, int64, error)
	SaveDecision(context.Context, int64, int64, string, string, string, float64) (bool, error)
	ReplaceDecision(context.Context, int64, int64, string, string, string, float64) (bool, error)
	LatestDecision(context.Context, int64) (store.DecisionCheckpoint, error)
}

type Status struct {
	Runtime        string  `json:"runtime"`
	Permissions    int     `json:"permissions"`
	Forms          int     `json:"forms"`
	Outcome        string  `json:"outcome,omitempty"`
	Confidence     float64 `json:"confidence,omitempty"`
	DecisionStatus string  `json:"decision_status,omitempty"`
	DecisionError  string  `json:"decision_error,omitempty"`
}

type state struct {
	sessionID      int64
	runtime        string
	permissions    map[string]bool
	forms          map[string]bool
	outcome        string
	confidence     float64
	decisionStatus string
	decisionError  string
}

type worker struct {
	kind, instance string
	client         harness.Monitor
	db             bindings
	notify         func()
	refresh        chan struct{}
	mu             sync.Mutex
	connected      bool
	syncing        bool
	generation     uint64
	events         []harness.Observation
	states         map[string]*state
	ctx            context.Context
	scheduler      *decision.Scheduler
	debounce       time.Duration
}

type Manager struct{ workers []*worker }

type DecisionConfig struct {
	Evaluator decision.Evaluator
	Debounce  time.Duration
}

func New(db bindings, adapters []harness.Adapter, notify func(), configs ...DecisionConfig) *Manager {
	m := &Manager{}
	var decisionConfig DecisionConfig
	if len(configs) > 0 {
		decisionConfig = configs[0]
	}
	for _, adapter := range adapters {
		client, ok := adapter.Client.(harness.Monitor)
		if ok {
			w := &worker{kind: adapter.Type, instance: adapter.InstanceKey, client: client,
				db: db, notify: notify, refresh: make(chan struct{}, 1), states: map[string]*state{}, debounce: decisionConfig.Debounce}
			if _, ok := db.(decisionStore); ok && decisionConfig.Evaluator != nil && decisionConfig.Debounce > 0 {
				w.scheduler = decision.NewScheduler(decisionConfig.Debounce, decisionConfig.Evaluator)
			}
			m.workers = append(m.workers, w)
		}
	}
	return m
}

func (m *Manager) Start(ctx context.Context) {
	for _, w := range m.workers {
		go w.run(ctx)
	}
}

// Refresh is called after a binding changes, not on a polling interval.
func (m *Manager) Refresh() {
	for _, w := range m.workers {
		w.mu.Lock()
		for _, state := range w.states {
			if w.scheduler != nil {
				w.scheduler.Invalidate(state.sessionID)
			}
		}
		select {
		case w.refresh <- struct{}{}:
		default:
		}
		w.mu.Unlock()
	}
}

func (m *Manager) Status(session store.Session) Status {
	for _, w := range m.workers {
		if w.kind != session.HarnessType || w.instance != session.InstanceKey {
			continue
		}
		w.mu.Lock()
		s := w.states[session.ExternalID]
		status := Status{Runtime: "UNKNOWN"}
		if w.connected && s != nil && s.runtime != "UNKNOWN" {
			status = Status{Runtime: s.runtime, Permissions: len(s.permissions), Forms: len(s.forms),
				Outcome: s.outcome, Confidence: s.confidence, DecisionStatus: s.decisionStatus, DecisionError: s.decisionError}
		}
		w.mu.Unlock()
		return status
	}
	return Status{Runtime: "UNKNOWN"}
}

// Retry schedules a one-off evaluation for a bound idle session.
func (m *Manager) Retry(session store.Session) bool {
	for _, w := range m.workers {
		if w.kind != session.HarnessType || w.instance != session.InstanceKey || w.scheduler == nil {
			continue
		}
		w.mu.Lock()
		state := w.states[session.ExternalID]
		if !w.connected || state == nil || state.runtime != "IDLE" || len(state.permissions)+len(state.forms) != 0 {
			w.mu.Unlock()
			return false
		}
		w.scheduleDecision(state, session.ExternalID, true)
		w.mu.Unlock()
		return true
	}
	return false
}

func (w *worker) run(ctx context.Context) {
	for ctx.Err() == nil {
		streamCtx, cancel := context.WithCancel(ctx)
		var syncDone chan struct{}
		_ = w.client.Stream(streamCtx, func() error {
			w.mu.Lock()
			w.connected = true
			w.ctx = streamCtx
			w.generation++
			w.mu.Unlock()
			syncDone = make(chan struct{})
			go func() {
				defer close(syncDone)
				if !w.reconcile(streamCtx) {
					cancel()
					return
				}
				for {
					select {
					case <-streamCtx.Done():
						return
					case <-w.refresh:
						if !w.reconcile(streamCtx) {
							cancel()
							return
						}
					}
				}
			}()
			return nil
		}, w.observe)
		cancel()
		w.mu.Lock()
		w.connected = false
		w.generation++
		w.syncing = false
		w.events = nil
		if w.scheduler != nil {
			for _, state := range w.states {
				w.scheduler.Invalidate(state.sessionID)
			}
		}
		w.states = map[string]*state{}
		w.mu.Unlock()
		w.notify()
		if syncDone != nil {
			<-syncDone
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (w *worker) reconcile(ctx context.Context) bool {
	w.mu.Lock()
	if !w.connected {
		w.mu.Unlock()
		return false
	}
	gen := w.generation
	w.syncing = true
	w.events = nil
	w.mu.Unlock()
	sessions, err := w.db.BoundSessions(ctx)
	failed := err != nil
	next := map[string]*state{}
	if err == nil {
		for _, session := range sessions {
			if session.HarnessType != w.kind || session.InstanceKey != w.instance {
				continue
			}
			snapshot, err := w.client.Snapshot(ctx, session.ExternalID)
			if err != nil {
				if !errors.Is(err, harness.ErrNotFound) {
					failed = true
				}
				continue
			}
			s := &state{sessionID: session.ID, runtime: snapshot.Runtime, permissions: map[string]bool{}, forms: map[string]bool{}}
			for _, id := range snapshot.Permissions {
				s.permissions[id] = true
			}
			for _, id := range snapshot.Forms {
				s.forms[id] = true
			}
			next[session.ExternalID] = s
		}
	}
	w.mu.Lock()
	if !w.connected || w.generation != gen {
		w.mu.Unlock()
		return ctx.Err() == nil
	}
	for _, event := range w.events {
		apply(next[event.SessionID], event)
	}
	for id, state := range next {
		if err := w.persist(ctx, state); err != nil {
			delete(next, id)
			failed = true
		}
		if w.scheduler != nil && state.runtime == "IDLE" && len(state.permissions)+len(state.forms) == 0 {
			w.scheduleDecision(state, id, false)
		}
	}
	w.states = next
	w.events = nil
	w.syncing = false
	w.mu.Unlock()
	w.notify()
	return !failed
}

func (w *worker) observe(event harness.Observation) {
	w.mu.Lock()
	if w.syncing {
		// Invalidate reconciliation instead of silently dropping events.
		if len(w.events) >= 4096 {
			w.generation++
			w.syncing = false
			w.events = nil
			w.states = map[string]*state{}
			select {
			case w.refresh <- struct{}{}:
			default:
			}
			w.mu.Unlock()
			w.notify()
			return
		} else {
			w.events = append(w.events, event)
		}
		w.mu.Unlock()
		return
	}
	changed := apply(w.states[event.SessionID], event)
	if changed && event.Kind != "" {
		ctx := w.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if err := w.persist(ctx, w.states[event.SessionID]); err != nil {
			delete(w.states, event.SessionID)
			select {
			case w.refresh <- struct{}{}:
			default:
			}
		}
	}
	if changed && w.scheduler != nil {
		s := w.states[event.SessionID]
		if s != nil {
			if s.runtime != "IDLE" || len(s.permissions)+len(s.forms) != 0 {
				w.scheduler.Invalidate(s.sessionID)
				s.outcome = ""
				s.confidence = 0
				s.decisionStatus = ""
				s.decisionError = ""
			} else {
				w.scheduleDecision(s, event.SessionID, false)
			}
		}
	}
	w.mu.Unlock()
	if changed {
		w.notify()
	}
}

func (w *worker) scheduleDecision(s *state, externalID string, immediate bool) {
	source, ok := w.client.(harness.Turns)
	db, dbOK := w.db.(decisionStore)
	if !ok || !dbOK || w.scheduler == nil {
		return
	}
	sessionID := s.sessionID
	s.decisionStatus = "PENDING"
	s.decisionError = ""
	prepare := func(ctx context.Context) (decision.Input, error) {
		task, revision, err := db.DecisionTask(ctx, sessionID)
		if err != nil || task.Lifecycle != "IN_PROGRESS" {
			if err == nil {
				err = fmt.Errorf("task is not active")
			}
			return decision.Input{}, err
		}
		turns, err := source.RecentTurns(ctx, externalID, 3)
		if err != nil {
			return decision.Input{}, err
		}
		inputTurns := make([]decision.Turn, 0, len(turns))
		for _, turn := range turns {
			inputTurns = append(inputTurns, decision.Turn{ID: turn.ID, UserMessage: turn.UserMessage, AssistantFinal: turn.AssistantFinal})
		}
		return decision.Input{Task: decision.Task{Title: task.Title, Description: task.Description}, RecentTurns: inputTurns, TaskRevision: revision}, nil
	}
	commit := func(ctx context.Context, input decision.Input, result decision.Result, evalErr error) {
		if evalErr != nil {
			log.Printf("decision evaluation failed (session_id=%d): %v", sessionID, evalErr)
			w.mu.Lock()
			if w.states[externalID] == s {
				s.decisionStatus = "FAILED"
				s.decisionError = "Could not evaluate recent turns. Check the decision provider and retry."
			}
			w.mu.Unlock()
			w.notify()
			return
		}
		task, revision, err := db.DecisionTask(ctx, sessionID)
		if err != nil || task.Lifecycle != "IN_PROGRESS" {
			w.markDecisionFailed(externalID, s, "Task changed before evaluation completed.")
			return
		}
		latestTurns, err := source.RecentTurns(ctx, externalID, 1)
		if err != nil || len(latestTurns) == 0 || latestTurns[0].ID != input.RecentTurns[0].ID || revision != input.TaskRevision {
			w.markDecisionFailed(externalID, s, "A newer turn or task change made this result stale.")
			return
		}
		latestID := input.RecentTurns[0].ID
		w.mu.Lock()
		defer w.mu.Unlock()
		if !w.connected || w.states[externalID] != s || s.runtime != "IDLE" || len(s.permissions)+len(s.forms) != 0 {
			return
		}
		var saved bool
		if immediate {
			saved, err = db.ReplaceDecision(ctx, sessionID, input.TaskRevision, latestID, result.Outcome, result.Model, result.Confidence)
			if err != nil || !saved {
				s.decisionStatus = "FAILED"
				s.decisionError = "Could not replace the previous decision checkpoint."
				w.notify()
				return
			}
		} else {
			saved, err = db.SaveDecision(ctx, sessionID, input.TaskRevision, latestID, result.Outcome, result.Model, result.Confidence)
		}
		if !immediate && (err != nil || !saved) {
			checkpoint, loadErr := db.LatestDecision(ctx, sessionID)
			if loadErr != nil || checkpoint.TurnID != latestID || checkpoint.TaskRevision != input.TaskRevision {
				s.decisionStatus = "FAILED"
				s.decisionError = "Could not save the decision checkpoint."
				w.notify()
				return
			}
			result.Outcome, result.Confidence = checkpoint.Outcome, checkpoint.Confidence
		}
		s.outcome, s.confidence = result.Outcome, result.Confidence
		s.decisionStatus = "READY"
		s.decisionError = ""
		w.notify()
	}
	if immediate {
		w.scheduler.ScheduleNow(w.ctx, sessionID, prepare, commit)
	} else {
		w.scheduler.Schedule(w.ctx, sessionID, prepare, commit)
	}
}

func (w *worker) markDecisionFailed(externalID string, s *state, message string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.states[externalID] != s {
		return
	}
	s.decisionStatus = "FAILED"
	s.decisionError = message
	w.notify()
}

func (w *worker) persist(ctx context.Context, s *state) error {
	permissions := make([]string, 0, len(s.permissions))
	forms := make([]string, 0, len(s.forms))
	for id := range s.permissions {
		permissions = append(permissions, id)
	}
	for id := range s.forms {
		forms = append(forms, id)
	}
	return w.db.SyncAttention(ctx, s.sessionID, permissions, forms)
}

func apply(s *state, event harness.Observation) bool {
	if s == nil {
		return false
	}
	changed := false
	if event.Runtime != "" && s.runtime != event.Runtime {
		s.runtime, changed = event.Runtime, true
	}
	var requests map[string]bool
	switch event.Kind {
	case "PERMISSION":
		requests = s.permissions
	case "FORM":
		requests = s.forms
	}
	if requests != nil && event.RequestID != "" {
		if event.Resolved && requests[event.RequestID] {
			delete(requests, event.RequestID)
			changed = true
		} else if !event.Resolved && !requests[event.RequestID] {
			requests[event.RequestID] = true
			changed = true
		}
	}
	return changed
}
