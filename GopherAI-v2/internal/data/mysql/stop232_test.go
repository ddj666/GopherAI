package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"errors"
	"testing"
	"time"
)

func TestV232Stop(t *testing.T) {
	db := openTestDB(t)
	s := NewChatStore(db)
	other := NewChatStore(db)
	ctx := t.Context()
	f := newTestSession(t, db)
	t.Cleanup(func() { db.Where("session_id=?", f.session).Delete(&model.Message{}) })
	for _, early := range []bool{true, false} {
		tr := insertProcessingTurn(t, db, f.owner, f.session)
		stop := func() error { return other.RequestStop(ctx, f.owner, tr.RequestID, tr.ExecutionID) }
		if e := other.markStop(ctx, "foreign", tr.RequestID, tr.ExecutionID); !errors.Is(e, ErrNotFound) {
			t.Fatal(e)
		}
		if e := other.markStop(ctx, f.owner, tr.RequestID, "previous"); !errors.Is(e, chat.ErrExecutionConflict) {
			t.Fatal(e)
		}
		status := model.ChatCompleted
		if early {
			if stop() != nil || stop() != nil {
				t.Fatal("repeat stop")
			}
			if stopped, e := s.MaintainTurn(ctx, turnLease(&tr), true); e != nil || !stopped {
				t.Fatal("stop lost", e)
			}
			stale := tr
			if e := s.SaveReply(ctx, f.owner, "late", status, &stale, &model.Session{}); !errors.Is(e, chat.ErrTurnConflict) {
				t.Fatal("completion won", e)
			}
			status = model.ChatStopped
		}
		if e := s.SaveReply(ctx, f.owner, "partial", status, &tr, &model.Session{}); e != nil {
			t.Fatal(e)
		}
		if e := stop(); e != nil {
			t.Fatal(e)
		}
		saved, e := other.ReadTurn(ctx, f.owner, tr.RequestID)
		if e != nil || saved.Status != status || saved.ReplyID == nil || saved.LeaseUntil != nil {
			t.Fatal("terminal state", e)
		}
	}
	tr := insertProcessingTurn(t, db, f.owner, f.session)
	if e := other.RequestStop(ctx, f.owner, tr.RequestID, tr.ExecutionID); e != nil {
		t.Fatal(e)
	}
	expire232(t, db, &tr)
	short, done := context.WithTimeout(ctx, 3*time.Second)
	defer done()
	if n, e := s.RecoverTurns(short, false); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	saved, e := s.ReadTurn(ctx, f.owner, tr.RequestID)
	if e != nil || saved.Status != model.ChatStopped || saved.ReplyID != nil {
		t.Fatal("expired stop", e)
	}
}

func TestV232ImmediateStop(t *testing.T) {
	db := openTestDB(t)
	s := NewChatStore(db)
	ctx := t.Context()
	f := newTestSession(t, db)
	turn := insertProcessingTurn(t, db, f.owner, f.session)
	result := make(chan error, 1)
	go func() { result <- s.RequestStop(ctx, f.owner, turn.RequestID, "next") }()
	if e := db.Model(&turn).UpdateColumn("execution_id", "next").Error; e != nil {
		t.Fatal(e)
	}
	if e := <-result; e != nil {
		t.Fatal(e)
	}
	got, e := s.ReadTurn(ctx, f.owner, turn.RequestID)
	if e != nil || got.StopRequestedAt == nil {
		t.Fatal("lost early stop", e)
	}
}
