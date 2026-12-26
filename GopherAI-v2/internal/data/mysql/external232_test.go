package mysql

import (
	"GopherAI/internal/domain/external"
	"GopherAI/model"
	"errors"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestV232ExternalReceipt(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	f := newTestSession(t, db)
	s := NewChatStore(db)
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.AutoMigrate(&model.ChatImage{}))
	t.Cleanup(func() {
		db.Where("user_name=?", f.owner).Delete(&model.ExternalMessageReceipt{})
		db.Where("session_id=?", f.session).Delete(&model.Message{})
	})
	var before model.Session
	must(db.Where("id=?", f.session).Take(&before).Error)
	m := external.Message{SessionID: f.session, EventID: uuid.NewString(), UserName: f.owner, Content: "original", IsUser: true}
	for i := 0; i < 2; i++ {
		dup, e := s.SaveExternal(ctx, m, nil)
		must(e)
		if dup != (i == 1) {
			t.Fatal(i)
		}
	}
	m.Content = "conflict"
	if _, e := s.SaveExternal(ctx, m, nil); !errors.Is(e, external.ErrConflict) {
		t.Fatal(e)
	}
	m.UserName = "other"
	if _, e := s.SaveExternal(ctx, m, nil); !errors.Is(e, external.ErrInvalid) {
		t.Fatal(e)
	}
	m.UserName = f.owner
	m.EventID = uuid.NewString()
	m.ImageID = uuid.NewString()
	if _, e := s.SaveExternal(ctx, m, func(string, string) error { return nil }); !errors.Is(e, external.ErrInvalid) {
		t.Fatal(e)
	}
	foreign := model.ChatImage{ID: m.ImageID, UserName: "other", Status: "pending", ExpiresAt: time.Now().Add(time.Hour)}
	must(db.Create(&foreign).Error)
	t.Cleanup(func() { db.Delete(&foreign) })
	if _, e := s.SaveExternal(ctx, m, func(string, string) error {
		t.Fatal("access to foreign image")
		return nil
	}); !errors.Is(e, external.ErrInvalid) {
		t.Fatal("foreign image", e)
	}
	var n int64
	must(db.Model(&model.ExternalMessageReceipt{}).Where("user_name=?", f.owner).Count(&n).Error)
	if n != 1 {
		t.Fatal("receipt rollback", n)
	}
	page, e := s.SavedHistory(ctx, f.owner, f.session, nil, nil)
	must(e)
	if page.Total != 1 || page.History[0].Content != "original" {
		t.Fatal("history")
	}
	var after model.Session
	must(db.Where("id=?", f.session).Take(&after).Error)
	if after.HistoryVersion != before.HistoryVersion+1 {
		t.Fatal("version")
	}
}
