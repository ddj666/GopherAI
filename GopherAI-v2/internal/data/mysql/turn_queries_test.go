package mysql

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestPromptMemoryRevisionAndScope(t *testing.T) {
	db := openTestDB(t)
	f := newTestSession(t, db)
	q := model.Message{SessionID: f.session, ID: 10, CreatedAt: time.Now().Add(-time.Hour)}
	if err := db.Model(&model.Session{}).Where("id = ?", f.session).UpdateColumn("memory_revision", 7).Error; err != nil {
		t.Fatal(err)
	}
	check := func(retry bool, want int) {
		t.Helper()
		rows, v, err := PromptMemories(t.Context(), db, f.owner, q, retry)
		if err != nil || v != 7 || len(rows) != want {
			t.Fatalf("version=%d count=%d err=%v", v, len(rows), err)
		}
		if want > 0 && (rows[0].MemoryGroupID != "active" || !slices.Equal(rows[0].DocumentIDs, []uint{5, 6})) {
			t.Fatal("invalid memory payload")
		}
	}
	check(false, 0)
	m := insertMemory(t, db, f.owner, f.session, "theme", "dark", memoryActive, "active")
	m.DocumentIDs = []uint{5, 6}
	if err := db.Save(&m).Error; err != nil {
		t.Fatal(err)
	}
	insertMemory(t, db, f.owner, f.session, "other", "removed", memoryDeleted, "deleted")
	check(false, 1)
	check(true, 0)
	q.CreatedAt = time.Now().Add(time.Hour)
	check(true, 1)
	if _, _, err := PromptMemories(t.Context(), db, "other", q, false); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("other owner: %v", err)
	}
}

func TestPrepareTurnSessionAndDocumentScope(t *testing.T) {
	db := openTestDB(t)
	if err := db.AutoMigrate(&model.User{}, &model.Document{}, &model.SessionDocument{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{Username: uuid.NewString()}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Unscoped().Delete(&user) })
	doc := model.Document{UserID: user.ID, FileName: "test.md", Content: "test"}
	if err := db.Create(&doc).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Where("document_id = ?", doc.ID).Delete(&model.SessionDocument{})
		db.Unscoped().Delete(&doc)
		db.Where("user_name = ?", user.Username).Delete(&model.ChatTurn{})
		db.Unscoped().Where("user_name = ?", user.Username).Delete(&model.Message{})
		db.Unscoped().Where("user_name = ?", user.Username).Delete(&model.Session{})
	})
	store := NewChatStore(db)
	req := PrepareTurnInput{ExecutionID: uuid.NewString(), RequestID: uuid.NewString(), Title: "test", Question: "first", DocumentScope: &DocumentScopeRequest{Mode: SelectedDocuments, DocumentIDs: []string{fmt.Sprint(doc.ID)}}}
	var p PreparedTurn
	turn, q, run, err := store.PrepareTurn(t.Context(), user.Username, req, &p, nil)
	if err != nil || !run || !p.NewSession || p.Session.Title != req.Title || p.Session.CreatedAt.IsZero() || turn.HistoryVersion != 1 || !slices.Equal(p.Documents.IDs, []uint{doc.ID}) {
		t.Fatalf("first run=%v err=%v", run, err)
	}
	_, again, run, err := store.PrepareTurn(t.Context(), user.Username, req, &PreparedTurn{}, nil)
	if err != nil || run || again.ID != q.ID {
		t.Fatalf("duplicate run=%v err=%v", run, err)
	}
	stale := turn
	stale.ExecutionID = uuid.NewString()
	if err := store.SaveReply(t.Context(), user.Username, "old", model.ChatCompleted, &stale, &model.Session{}); !errors.Is(err, chat.ErrTurnConflict) {
		t.Fatalf("old execution: %v", err)
	}
	if err := db.Model(&model.Session{}).Where("id = ?", turn.SessionID).UpdateColumn("title", "new").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReply(t.Context(), user.Username, "ok", model.ChatCompleted, &turn, &p.Session); err != nil || p.Session.Title != "new" || p.Session.HistoryVersion != 2 {
		t.Fatalf("reply: %v", err)
	}
	req = PrepareTurnInput{SessionID: turn.SessionID, ExecutionID: uuid.NewString(), RequestID: uuid.NewString(), Question: "second"}
	next, _, run, err := store.PrepareTurn(t.Context(), user.Username, req, &p, nil)
	if err != nil || !run || p.NewSession || next.HistoryVersion != 3 || p.Session.SummaryRevision != 1 || !slices.Equal(p.Documents.IDs, []uint{doc.ID}) {
		t.Fatalf("continuation run=%v err=%v", run, err)
	}
}
