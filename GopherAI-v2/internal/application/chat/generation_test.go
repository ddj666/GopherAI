package chat

import (
	"GopherAI/internal/domain/chat"
	"context"
	"testing"
	"time"
)

func TestStopOnlyAffectsItsExecution(t *testing.T) {
	manager := NewGenerationManager()
	oldKey := Execution{Owner: "owner", RequestID: "question", ExecutionID: "first"}
	newKey := Execution{Owner: "owner", RequestID: "question", ExecutionID: "retry"}
	old, _ := manager.Register(t.Context(), oldKey)
	current, _ := manager.Register(t.Context(), newKey)
	defer manager.Release(old)
	defer manager.Release(current)

	if err := old.Append("partial"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- manager.Stop(ctx, oldKey) }()
	select {
	case <-old.Context().Done():
	case <-ctx.Done():
		t.Fatal("stop did not cancel the old generation")
	}
	outcome, err := old.Finish(Outcome{Status: chat.Completed}, func(Outcome) error { return nil })
	if err != nil || outcome.Status != chat.Stopped || outcome.Content != "partial" {
		t.Fatalf("unexpected stop outcome: %+v, %v", outcome, err)
	}
	manager.Release(old)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if _, found := manager.Get(oldKey); found || current.Context().Err() != nil {
		t.Fatal("old execution was retained or new execution was canceled")
	}
}

func TestLateStopKeepsCommittedCompletion(t *testing.T) {
	manager := NewGenerationManager()
	key := Execution{Owner: "owner", RequestID: "question", ExecutionID: "first"}
	run, _ := manager.Register(t.Context(), key)
	defer manager.Release(run)

	outcome, err := run.Finish(Outcome{Status: chat.Completed, Content: "complete"}, func(Outcome) error { return nil })
	if err != nil || outcome.Status != chat.Completed {
		t.Fatalf("unexpected completion outcome: %+v, %v", outcome, err)
	}
	run.stop()
	if run.Context().Err() != nil {
		t.Fatal("a late stop canceled a completed generation")
	}
}

func TestScreeningIsNotATool(t *testing.T) {
	g := &Generation{}
	_, changed, err := g.Advance("screening", "", "正在筛选相关段落")
	if err != nil || !changed || g.stoppedStep() != nil {
		t.Fatal("screening recorded as tool", err)
	}
}
