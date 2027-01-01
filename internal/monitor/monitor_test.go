package monitor

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/daussho/demiurge/internal/decision"
	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
)

type fakeBindings struct{ sessions []store.Session }

func (f fakeBindings) BoundSessions(context.Context) ([]store.Session, error) { return f.sessions, nil }
func (f fakeBindings) SyncAttention(context.Context, int64, []string, []string) error {
	return nil
}

type decisionBindings struct {
	fakeBindings
	task     store.Task
	saved    chan store.DecisionCheckpoint
	replaced chan store.DecisionCheckpoint
}

func (f *decisionBindings) DecisionTask(context.Context, int64) (store.Task, int64, error) {
	return f.task, 7, nil
}
func (f *decisionBindings) SaveDecision(_ context.Context, _ int64, revision int64, turn, outcome, model string, confidence float64) (bool, error) {
	if revision != 7 {
		return false, nil
	}
	select {
	case f.saved <- store.DecisionCheckpoint{TurnID: turn, Outcome: outcome, Model: model, Confidence: confidence}:
	default:
	}
	return true, nil
}
func (f *decisionBindings) ReplaceDecision(ctx context.Context, sessionID, revision int64, turn, outcome, model string, confidence float64) (bool, error) {
	if f.replaced != nil {
		select {
		case f.replaced <- store.DecisionCheckpoint{TurnID: turn, Outcome: outcome, Model: model, Confidence: confidence}:
		default:
		}
		return true, nil
	}
	return f.SaveDecision(ctx, sessionID, revision, turn, outcome, model, confidence)
}
func (f *decisionBindings) LatestDecision(context.Context, int64) (store.DecisionCheckpoint, error) {
	return store.DecisionCheckpoint{}, nil
}

type decisionMonitor struct{ turn string }

func (f *decisionMonitor) Snapshot(context.Context, string) (harness.Snapshot, error) {
	return harness.Snapshot{Runtime: "RUNNING"}, nil
}
func (f *decisionMonitor) Stream(context.Context, func() error, func(harness.Observation)) error {
	return nil
}
func (f *decisionMonitor) RecentTurns(context.Context, string, int) ([]harness.Turn, error) {
	return []harness.Turn{{ID: f.turn, UserMessage: "do", AssistantFinal: "done"}}, nil
}

type fakeMonitor struct {
	ready   chan struct{}
	release chan struct{}
}

type reconnectMonitor struct {
	disconnect chan struct{}
	events     chan harness.Observation
}

func (f *reconnectMonitor) Snapshot(context.Context, string) (harness.Snapshot, error) {
	return harness.Snapshot{Runtime: "IDLE"}, nil
}

func (f *reconnectMonitor) Stream(ctx context.Context, connected func() error, observe func(harness.Observation)) error {
	if err := connected(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-f.disconnect:
			return errors.New("disconnected")
		case event := <-f.events:
			observe(event)
		}
	}
}

func TestReconnectReconciles(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := &reconnectMonitor{disconnect: make(chan struct{}), events: make(chan harness.Observation)}
	updates := make(chan struct{}, 20)
	w := &worker{kind: "a", instance: "server", client: client, db: fakeBindings{[]store.Session{
		{HarnessType: "a", InstanceKey: "server", ExternalID: "ses_one"},
	}}, notify: func() { updates <- struct{}{} }, refresh: make(chan struct{}, 1), states: map[string]*state{}}
	manager := &Manager{workers: []*worker{w}}
	binding := store.Session{HarnessType: "a", InstanceKey: "server", ExternalID: "ses_one"}
	go w.run(ctx)
	wait := func(runtime string) {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for manager.Status(binding).Runtime != runtime {
			select {
			case <-updates:
			case <-timer.C:
				t.Fatalf("timed out waiting for %s, got %+v", runtime, manager.Status(binding))
			}
		}
	}
	wait("IDLE")
	client.events <- harness.Observation{SessionID: "ses_one", Runtime: "RUNNING"}
	wait("RUNNING")
	client.disconnect <- struct{}{}
	wait("UNKNOWN")
	wait("IDLE")
}

func (f *fakeMonitor) Snapshot(ctx context.Context, _ string) (harness.Snapshot, error) {
	close(f.ready)
	select {
	case <-f.release:
		return harness.Snapshot{Runtime: "IDLE", Permissions: []string{"p1"}}, nil
	case <-ctx.Done():
		return harness.Snapshot{}, ctx.Err()
	}
}

func (f *fakeMonitor) Stream(context.Context, func() error, func(harness.Observation)) error {
	return nil
}

func TestReconcilePreservesConcurrentEvents(t *testing.T) {
	client := &fakeMonitor{ready: make(chan struct{}), release: make(chan struct{})}
	w := &worker{kind: "a", instance: "server", client: client, db: fakeBindings{[]store.Session{
		{HarnessType: "a", InstanceKey: "server", ExternalID: "ses_one"},
	}}, notify: func() {}, refresh: make(chan struct{}, 1), connected: true, states: map[string]*state{}}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); w.reconcile(t.Context()) }()
	select {
	case <-client.ready:
	case <-time.After(time.Second):
		t.Fatal("snapshot did not start")
	}
	w.observe(harness.Observation{SessionID: "ses_one", Runtime: "RUNNING"})
	w.observe(harness.Observation{SessionID: "ses_one", Kind: "PERMISSION", RequestID: "p1", Resolved: true})
	w.observe(harness.Observation{SessionID: "ses_one", Kind: "FORM", RequestID: "f1"})
	w.observe(harness.Observation{SessionID: "ses_one", Kind: "FORM", RequestID: "f1"})
	close(client.release)
	wg.Wait()
	s := w.states["ses_one"]
	if s == nil || s.runtime != "RUNNING" || len(s.permissions) != 0 || len(s.forms) != 1 {
		t.Fatalf("reconciled state = %+v", s)
	}
	if changed := apply(s, harness.Observation{Kind: "FORM", RequestID: "f1"}); changed {
		t.Fatal("duplicate request changed state")
	}
}

func TestDisconnectedIsUnknown(t *testing.T) {
	w := &worker{kind: "a", instance: "server", states: map[string]*state{
		"ses_one": {runtime: "RUNNING", permissions: map[string]bool{"p1": true}},
	}}
	manager := &Manager{workers: []*worker{w}}
	binding := store.Session{HarnessType: "a", InstanceKey: "server", ExternalID: "ses_one"}
	if got := manager.Status(binding); got.Runtime != "UNKNOWN" || got.Permissions != 0 {
		t.Fatalf("disconnected status = %+v", got)
	}
	w.connected = true
	if got := manager.Status(binding); got.Runtime != "RUNNING" || got.Permissions != 1 {
		t.Fatalf("connected status = %+v", got)
	}
}

func TestEventBufferOverflowInvalidates(t *testing.T) {
	notified := 0
	w := &worker{connected: true, syncing: true, refresh: make(chan struct{}, 1),
		states: map[string]*state{"ses_one": {runtime: "IDLE"}},
		events: make([]harness.Observation, 4096), notify: func() { notified++ }}
	w.observe(harness.Observation{SessionID: "ses_one", Runtime: "RUNNING"})
	if w.syncing || len(w.states) != 0 || w.generation != 1 || notified != 1 {
		t.Fatalf("overflow did not invalidate state: %+v", w)
	}
	select {
	case <-w.refresh:
	default:
		t.Fatal("overflow did not request reconciliation")
	}
}

func TestIdleSessionSchedulesDecision(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := &decisionBindings{
		fakeBindings: fakeBindings{sessions: []store.Session{{ID: 1, TaskID: 2, HarnessType: "test", InstanceKey: "server", ExternalID: "ses_one", State: "BOUND"}}},
		task:         store.Task{ID: 2, Lifecycle: "IN_PROGRESS", Title: "test"},
		saved:        make(chan store.DecisionCheckpoint, 1),
	}
	client := &decisionMonitor{turn: "turn-1"}
	evaluator := evaluatorMonitor(func(context.Context, decision.Input) (decision.Result, error) {
		return decision.Result{Outcome: "RESULT_READY", Model: "laya:multilingual", Confidence: .8}, nil
	})
	w := &worker{kind: "test", instance: "server", client: client, db: db, notify: func() {},
		refresh: make(chan struct{}, 1), states: map[string]*state{}, scheduler: decision.NewScheduler(time.Millisecond, evaluator)}
	w.ctx = ctx
	w.connected = true
	w.states["ses_one"] = &state{sessionID: 1, runtime: "RUNNING", permissions: map[string]bool{}, forms: map[string]bool{}}
	w.observe(harness.Observation{SessionID: "ses_one", Runtime: "IDLE"})
	select {
	case checkpoint := <-db.saved:
		if checkpoint.TurnID != "turn-1" || checkpoint.Outcome != "RESULT_READY" {
			t.Fatalf("checkpoint = %+v", checkpoint)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("decision was not saved")
	}
}

func TestManualDecisionRetryReplacesCheckpoint(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := &decisionBindings{
		fakeBindings: fakeBindings{sessions: []store.Session{{ID: 1, TaskID: 2, HarnessType: "test", InstanceKey: "server", ExternalID: "ses_one", State: "BOUND"}}},
		task:         store.Task{ID: 2, Lifecycle: "IN_PROGRESS", Title: "test"},
		saved:        make(chan store.DecisionCheckpoint, 1),
		replaced:     make(chan store.DecisionCheckpoint, 1),
	}
	client := &decisionMonitor{turn: "turn-1"}
	evaluator := evaluatorMonitor(func(context.Context, decision.Input) (decision.Result, error) {
		return decision.Result{Outcome: "NO_ACTION", Model: "local-qwen", Confidence: .9}, nil
	})
	w := &worker{kind: "test", instance: "server", client: client, db: db, notify: func() {},
		refresh: make(chan struct{}, 1), states: map[string]*state{}, scheduler: decision.NewScheduler(time.Second, evaluator)}
	w.ctx = ctx
	w.connected = true
	state := &state{sessionID: 1, runtime: "IDLE", permissions: map[string]bool{}, forms: map[string]bool{}}
	w.states["ses_one"] = state
	w.scheduleDecision(state, "ses_one", true)
	select {
	case checkpoint := <-db.replaced:
		if checkpoint.Outcome != "NO_ACTION" || checkpoint.Model != "local-qwen" {
			t.Fatalf("replacement checkpoint = %+v", checkpoint)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("manual retry did not replace prior checkpoint")
	}
	select {
	case checkpoint := <-db.saved:
		t.Fatalf("manual retry used idempotent save: %+v", checkpoint)
	default:
	}
}

func TestDecisionFailureLogsCauseWithoutConversation(t *testing.T) {
	oldWriter := log.Writer()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(oldWriter)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := &decisionBindings{
		fakeBindings: fakeBindings{sessions: []store.Session{{ID: 41, TaskID: 2, HarnessType: "test", InstanceKey: "server", ExternalID: "ses_one", State: "BOUND"}}},
		task:         store.Task{ID: 2, Lifecycle: "IN_PROGRESS", Title: "private synthetic task"},
		saved:        make(chan store.DecisionCheckpoint, 1),
	}
	notify := make(chan struct{}, 1)
	evaluator := evaluatorMonitor(func(context.Context, decision.Input) (decision.Result, error) {
		return decision.Result{}, errors.New("decision endpoint returned HTTP 503")
	})
	w := &worker{kind: "test", instance: "server", client: &decisionMonitor{turn: "turn-1"}, db: db,
		notify: func() { notify <- struct{}{} }, refresh: make(chan struct{}, 1), states: map[string]*state{},
		scheduler: decision.NewScheduler(time.Millisecond, evaluator)}
	w.ctx = ctx
	w.connected = true
	w.states["ses_one"] = &state{sessionID: 41, runtime: "IDLE", permissions: map[string]bool{}, forms: map[string]bool{}}
	w.scheduleDecision(w.states["ses_one"], "ses_one", true)

	select {
	case <-notify:
	case <-time.After(3 * time.Second):
		t.Fatal("failed decision did not notify")
	}
	output := logs.String()
	for _, want := range []string{"decision evaluation failed", "session_id=41", "HTTP 503"} {
		if !strings.Contains(output, want) {
			t.Errorf("log missing %q: %s", want, output)
		}
	}
	for _, unwanted := range []string{"private synthetic task", "AssistantFinal", "done"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("log leaked conversation content %q: %s", unwanted, output)
		}
	}
}

type evaluatorMonitor func(context.Context, decision.Input) (decision.Result, error)

func (f evaluatorMonitor) Evaluate(ctx context.Context, input decision.Input) (decision.Result, error) {
	return f(ctx, input)
}
