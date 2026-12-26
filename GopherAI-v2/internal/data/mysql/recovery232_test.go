package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sync"
	"testing"
)

func TestV232Recovery(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	s := NewChatStore(db)
	f := newTestSession(t, db)
	turn := insertProcessingTurn(t, db, f.owner, f.session)
	if n, e := s.RecoverTurns(ctx, false); e != nil || n != 0 {
		t.Fatalf("active %d %v", n, e)
	}
	expire232(t, db, &turn)
	var wg sync.WaitGroup
	counts := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, e := NewChatStore(db).RecoverTurns(ctx, false)
			if e != nil {
				t.Error(e)
			}
			counts <- n
		}()
	}
	wg.Wait()
	if <-counts+<-counts != 1 {
		t.Fatal("recovery race")
	}
	got, e := s.ReadTurn(ctx, f.owner, turn.RequestID)
	if e != nil || got.ErrorCode != chat.GenerationInterrupted || got.Status != model.ChatFailed || got.LeaseUntil != nil {
		t.Fatal("incorrect recovery", e)
	}
	if e = s.SaveReply(ctx, f.owner, "stale", model.ChatCompleted, &turn, &model.Session{}); e == nil {
		t.Fatal("late write accepted")
	}
	var n int64
	if e = db.Model(&model.Message{}).Where("session_id=?", f.session).Count(&n).Error; e != nil || n != 0 {
		t.Fatal("orphan reply")
	}
	old := insertProcessingTurn(t, db, f.owner, f.session)
	if err := db.Model(&old).UpdateColumns(map[string]any{"lease_until": nil, "lease_token": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if n, e := s.RecoverTurns(ctx, false); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if n, e := s.RecoverTurns(ctx, true); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
func TestV232PinsAndFastRecovery(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	s := NewChatStore(db)
	f := newTestSession(t, db)
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.AutoMigrate(&model.User{}, &model.Document{}, &model.DocumentSection{}, &model.SessionDocument{}))
	user := model.User{Username: f.owner}
	must(db.Create(&user).Error)
	doc := model.Document{UserID: user.ID, Content: "pin", FileName: "sample.md"}
	must(db.Create(&doc).Error)
	t.Cleanup(func() {
		db.Unscoped().Delete(&doc)
		db.Unscoped().Delete(&user)
		db.Where("session_id=?", f.session).Delete(&model.Message{})
	})
	old := insertProcessingTurn(t, db, f.owner, f.session)
	must(db.Model(&old).UpdateColumn("document_ids", gorm.Expr("JSON_ARRAY(?)", doc.ID)).Error)
	must(db.Delete(&doc).Error)
	d := NewDocuments(db)
	must(d.PurgeAfterRestart(ctx))
	var fresh model.Document
	must(db.Unscoped().Take(&fresh, doc.ID).Error)
	if fresh.Content != "pin" {
		t.Fatal("lost pin")
	}
	expire232(t, db, &old)
	req := PrepareTurnInput{SessionID: f.session, RequestID: uuid.NewString(), ExecutionID: uuid.NewString(), Question: "new"}
	turn, _, run, e := s.PrepareTurn(ctx, f.owner, req, &PreparedTurn{}, nil)
	must(e)
	if !run || turn.LeaseToken == "" {
		t.Fatal("not started")
	}
	must(d.PurgeAfterRestart(ctx))
	must(db.Unscoped().Take(&fresh, doc.ID).Error)
	if fresh.Content != "" {
		t.Fatal("not released")
	}
}
