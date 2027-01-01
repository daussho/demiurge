package decision

import (
	"context"
	"sync"
	"time"
)

// Evaluator classifies a single completed turn.
type Evaluator interface {
	Evaluate(context.Context, Input) (Result, error)
}

// Scheduler debounces work independently for each session. The caller must
// invalidate a session on new work, disconnection or lifecycle changes.
type Scheduler struct {
	mu       sync.Mutex
	delay    time.Duration
	evaluate Evaluator
	sessions map[int64]*scheduled
}

type scheduled struct {
	cancel context.CancelFunc
}

func NewScheduler(delay time.Duration, evaluator Evaluator) *Scheduler {
	return &Scheduler{delay: delay, evaluate: evaluator, sessions: make(map[int64]*scheduled)}
}

// Schedule replaces pending work for a session. prepare and commit must check
// their own persistent preconditions; commit is called only while the work is
// current. commit must not call back into the scheduler. No automatic retry is
// performed on failure.
func (s *Scheduler) Schedule(ctx context.Context, sessionID int64, prepare func(context.Context) (Input, error), commit func(context.Context, Input, Result, error)) {
	s.schedule(ctx, sessionID, s.delay, prepare, commit)
}

// ScheduleNow replaces pending work and starts without the debounce delay.
func (s *Scheduler) ScheduleNow(ctx context.Context, sessionID int64, prepare func(context.Context) (Input, error), commit func(context.Context, Input, Result, error)) {
	s.schedule(ctx, sessionID, 0, prepare, commit)
}

func (s *Scheduler) schedule(ctx context.Context, sessionID int64, delay time.Duration, prepare func(context.Context) (Input, error), commit func(context.Context, Input, Result, error)) {
	s.mu.Lock()
	if old := s.sessions[sessionID]; old != nil {
		old.cancel()
	}
	workCtx, cancel := context.WithCancel(ctx)
	work := &scheduled{cancel: cancel}
	s.sessions[sessionID] = work
	s.mu.Unlock()
	go func() {
		defer cancel()
		defer func() {
			s.mu.Lock()
			if s.sessions[sessionID] == work {
				delete(s.sessions, sessionID)
			}
			s.mu.Unlock()
		}()
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-workCtx.Done():
			return
		case <-timer.C:
		}
		input, err := prepare(workCtx)
		var result Result
		if err == nil && workCtx.Err() == nil {
			result, err = s.evaluate.Evaluate(workCtx, input)
		}
		s.mu.Lock()
		if s.sessions[sessionID] != work || workCtx.Err() != nil {
			s.mu.Unlock()
			return
		}
		delete(s.sessions, sessionID)
		s.mu.Unlock()
		commit(workCtx, input, result, err)
	}()
}

// Invalidate cancels pending work and rejects any late evaluation result.
func (s *Scheduler) Invalidate(sessionID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if work := s.sessions[sessionID]; work != nil {
		work.cancel()
		delete(s.sessions, sessionID)
	}
}
