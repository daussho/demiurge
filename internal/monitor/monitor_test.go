package monitor

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/store"
)

type fakeBindings struct{ sessions []store.Session }

func (f fakeBindings) BoundSessions(context.Context) ([]store.Session, error) { return f.sessions, nil }
func (f fakeBindings) SyncAttention(context.Context, int64, []string, []string) error {
	return nil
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
