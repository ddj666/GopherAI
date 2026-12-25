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
