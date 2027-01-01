package decision

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type evaluatorFunc func(context.Context, Input) (Result, error)

func (f evaluatorFunc) Evaluate(ctx context.Context, input Input) (Result, error) {
	return f(ctx, input)
}

func TestSchedulerDebouncesPerSession(t *testing.T) {
	var calls atomic.Int32
	s := NewScheduler(30*time.Millisecond, evaluatorFunc(func(context.Context, Input) (Result, error) {
		calls.Add(1)
		return Result{Outcome: "RESULT_READY"}, nil
	}))
	done := make(chan int64, 3)
	prepare := func(context.Context) (Input, error) { return Input{}, nil }
	for _, id := range []int64{1, 1, 2} {
		s.Schedule(t.Context(), id, prepare, func(context.Context, Input, Result, error) { done <- id })
	}
	for range 2 {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("evaluation did not finish")
		}
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("got %d evaluations, want 2", got)
	}
}

func TestSchedulerRejectsLateResult(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{}, 1)
	s := NewScheduler(0, evaluatorFunc(func(context.Context, Input) (Result, error) {
		close(started)
		<-release // simulate an evaluator that does not respect cancellation
		return Result{Outcome: "RESULT_READY"}, nil
	}))
	s.Schedule(t.Context(), 1, func(context.Context) (Input, error) { return Input{}, nil },
		func(context.Context, Input, Result, error) { done <- struct{}{} })
	<-started
	s.Invalidate(1)
	close(release)
	select {
	case <-done:
		t.Fatal("stale result was committed")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSchedulerNowBypassesDebounce(t *testing.T) {
	done := make(chan struct{}, 1)
	s := NewScheduler(time.Second, evaluatorFunc(func(context.Context, Input) (Result, error) {
		return Result{Outcome: "NO_ACTION"}, nil
	}))
	s.ScheduleNow(t.Context(), 1, func(context.Context) (Input, error) { return Input{}, nil },
		func(context.Context, Input, Result, error) { done <- struct{}{} })
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("immediate evaluation waited for debounce")
	}
}
