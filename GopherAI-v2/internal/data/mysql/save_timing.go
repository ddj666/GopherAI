package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/chat"
	"context"
	"errors"
	"gorm.io/gorm"
	"time"
)

type saveTiming struct {
	metrics.SaveDetail
	phase   **int64
	started time.Time
}

func (s *saveTiming) next(field **int64) {
	now := time.Now()
	if s.phase != nil {
		ms := now.Sub(s.started).Milliseconds()
		*s.phase = &ms
	}
	s.started = now
	s.phase = field
}

// Use the same transaction and context as before. Callback exit brackets the
// commit/rollback phase, including driver overhead, not just the server round trip.
func (s *ChatStore) saveTransaction(ctx context.Context, body func(*gorm.DB, *saveTiming) error) error {
	m := metrics.From(ctx)
	defer m.Track(metrics.Save)()
	var timing saveTiming
	timing.next(&timing.Begin)
	err := metrics.GroupQueries(s.db.WithContext(ctx), metrics.DBTurn).Transaction(func(tx *gorm.DB) error {
		timing.next(&timing.Session)
		err := body(tx, &timing)
		if err == nil {
			timing.next(&timing.Commit)
		} else {
			timing.next(&timing.Rollback)
		}
		return err
	})
	timing.next(nil)
	switch {
	case err == nil:
		timing.State = "committed"
	case errors.Is(err, chat.ErrTurnConflict):
		timing.State = "conflict"
	case timing.Commit != nil:
		timing.State = "unconfirmed"
	case timing.Rollback != nil:
		timing.State = "rollback"
	default:
		timing.State = "begin_failed"
	}
	m.RecordSave(timing.SaveDetail)
	return classifyStorageError(err)
}
