// Package monitor maintains volatile observations without owning task lifecycle.
package monitor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
)

type bindings interface {
	BoundSessions(context.Context) ([]store.Session, error)
	SyncAttention(context.Context, int64, []string, []string) error
}

type Status struct {
	Runtime     string `json:"runtime"`
	Permissions int    `json:"permissions"`
	Forms       int    `json:"forms"`
}

type state struct {
	sessionID   int64
	runtime     string
	permissions map[string]bool
	forms       map[string]bool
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
}

type Manager struct{ workers []*worker }

func New(db bindings, adapters []harness.Adapter, notify func()) *Manager {
	m := &Manager{}
	for _, adapter := range adapters {
		client, ok := adapter.Client.(harness.Monitor)
		if ok {
			m.workers = append(m.workers, &worker{kind: adapter.Type, instance: adapter.InstanceKey, client: client,
				db: db, notify: notify, refresh: make(chan struct{}, 1), states: map[string]*state{}})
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
		select {
		case w.refresh <- struct{}{}:
		default:
		}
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
			status = Status{Runtime: s.runtime, Permissions: len(s.permissions), Forms: len(s.forms)}
		}
		w.mu.Unlock()
		return status
	}
	return Status{Runtime: "UNKNOWN"}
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
	w.mu.Unlock()
	if changed {
		w.notify()
	}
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
