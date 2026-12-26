package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"errors"
	"gorm.io/gorm"
	"testing"
)

func expire232(t *testing.T, db *gorm.DB, turn *model.ChatTurn) {
	t.Helper()
	if err := db.Model(turn).UpdateColumn("lease_until", gorm.Expr("UTC_TIMESTAMP(3)-INTERVAL 1 SECOND")).Error; err != nil {
		t.Fatal(err)
	}
}
func TestV232Lease(t *testing.T) {
	db := openTestDB(t)
	f := newTestSession(t, db)
	turn := insertProcessingTurn(t, db, f.owner, f.session)
	s := NewChatStore(db)
	ctx := t.Context()
	l := turnLease(&turn)
	if l.Token == "" {
		t.Fatal("empty token")
	}
	if err := db.Model(&turn).UpdateColumn("heartbeat_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	if stop, e := s.MaintainTurn(ctx, l, true); e != nil || stop {
		t.Fatal(e)
	}
	saved, e := s.ReadTurn(ctx, l.Owner, l.RequestID)
	if e != nil || saved.HeartbeatAt == nil || saved.LeaseUntil == nil || saved.HistoryVersion != turn.HistoryVersion {
		t.Fatal("lease")
	}
	stale := l
	stale.Token = "old"
	if _, e = s.MaintainTurn(ctx, stale, true); !errors.Is(e, chat.ErrTurnConflict) {
		t.Fatal(e)
	}
	expire232(t, db, &turn)
	if _, e = s.MaintainTurn(ctx, l, true); !errors.Is(e, chat.ErrTurnConflict) {
		t.Fatal(e)
	}
	if e = s.FailTurn(ctx, &turn, "old"); !errors.Is(e, chat.ErrTurnConflict) {
		t.Fatal(e)
	}
}
