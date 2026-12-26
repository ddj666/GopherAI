package app

import (
	"context"
	"testing"
	"time"
)

type blockedRecovery struct{ started, finished chan struct{} }

func (b blockedRecovery) RecoverTurns(ctx context.Context, legacy bool) (int, error) {
	if legacy {
		panic("online recovery must never claim legacy turns")
	}
	close(b.started)
	<-ctx.Done()
	close(b.finished)
	return 0, ctx.Err()
}
func (b blockedRecovery) PurgeAfterRestart(ctx context.Context) error { return ctx.Err() }
func TestV232JoinRecovery(t *testing.T) {
	b := blockedRecovery{make(chan struct{}), make(chan struct{})}
	stop := startRecovery(t.Context(), b, b)
	select {
	case <-b.started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker not started")
	}
	stop()
	select {
	case <-b.finished:
	default:
		t.Fatal("worker still running")
	}
}
