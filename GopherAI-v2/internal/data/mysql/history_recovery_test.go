package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"testing"
)

func TestSavedFailureRecovery(t *testing.T) {
	db := openTestDB(t)
	session := newTestSession(t, db)
	turn := insertProcessingTurn(t, db, session.owner, session.session)
	turn.Steps = []model.ToolStep{{Name: "search_document", Status: "failed", ErrorCode: "empty_scope", Output: "提示已更新"}}
	store := ChatStore{db: db}
	if err := store.FailTurn(t.Context(), &turn, chat.ErrImageNotFound.Error()); err != nil {
		t.Fatal(err)
	}
	rows := []historyRow{{Message: model.Message{ID: turn.UserMessageID, IsUser: true}}}
	history, err := makeHistoryEntries(db, session.owner, session.session, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].ErrorCode != chat.ImageMissing || len(history[0].Steps) != 1 || history[0].Steps[0].ErrorCode != "empty_scope" {
		t.Fatal("saved history lost recovery codes")
	}
}

func TestV232FailureRoundTrip(t *testing.T) {
	db := openTestDB(t)
	s := NewChatStore(db)
	f := newTestSession(t, db)
	tr := insertProcessingTurn(t, db, f.owner, f.session)
	tr.ErrorCode = chat.ModelTimeout
	// Deliberately use the old image text. The structured code takes precedence.
	if err := s.FailTurn(t.Context(), &tr, chat.ErrImageNotFound.Error()); err != nil {
		t.Fatal(err)
	}
	saved, e := s.ReadTurn(t.Context(), f.owner, tr.RequestID)
	if e != nil || saved.ErrorCode != chat.ModelTimeout {
		t.Fatal(e, saved.ErrorCode)
	}
	rows := []historyRow{{Message: model.Message{ID: tr.UserMessageID, IsUser: true}}}
	got, e := makeHistoryEntries(db, f.owner, f.session, rows)
	if e != nil || len(got) != 1 || got[0].ErrorCode != chat.ModelTimeout {
		t.Fatal(e, got)
	}
}
