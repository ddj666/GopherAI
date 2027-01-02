package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// A process can own several generations, but each attempt has a unique token.
var processID = uuid.NewString()

func claimTurn(tx *gorm.DB, turn *model.ChatTurn, worker string) error {
	if worker == "" {
		worker = processID
	}
	turn.WorkerID, turn.LeaseToken = worker, uuid.NewString()
	turn.StopRequestedAt = nil
	turn.ErrorCode = ""
	lease := map[string]any{"worker_id": worker, "lease_token": turn.LeaseToken,
		"lease_until": leaseDeadline(), "heartbeat_at": gorm.Expr("UTC_TIMESTAMP(3)"), "stop_requested_at": nil, "error_code": nil}
	r := tx.Model(turn).Where("execution_id=? AND status=?", turn.ExecutionID, model.ChatProcessing).UpdateColumns(lease)
	return checkTurnUpdate(r)
}

func checkTurnUpdate(r *gorm.DB) error {
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return chat.ErrTurnConflict
	}
	return nil
}

func leaseDeadline() any {
	return gorm.Expr("TIMESTAMPADD(SECOND, ?, UTC_TIMESTAMP(3))", int(chat.LeaseDuration.Seconds()))
}
func activeTurn(tx *gorm.DB, l chat.Lease) *gorm.DB {
	return tx.Model(&model.ChatTurn{}).Where("user_name=? AND request_id=? AND execution_id=? AND worker_id=? AND lease_token=? AND status=? AND lease_until > UTC_TIMESTAMP(3)", l.Owner, l.RequestID, l.ExecutionID, l.WorkerID, l.Token, model.ChatProcessing)
}
func turnLease(t *model.ChatTurn) chat.Lease {
	return chat.Lease{Owner: t.UserName, RequestID: t.RequestID, ExecutionID: t.ExecutionID, WorkerID: t.WorkerID, Token: t.LeaseToken}
}

// MaintainTurn returns true when a persistent stop was requested. All times
// are measured on the database, never against another worker's local clock.
func (s *ChatStore) MaintainTurn(ctx context.Context, l chat.Lease, renew bool) (bool, error) {
	db := s.db.WithContext(ctx)
	if renew {
		r := activeTurn(db, l).Where("stop_requested_at IS NULL").UpdateColumns(map[string]any{"heartbeat_at": gorm.Expr("UTC_TIMESTAMP(3)"), "lease_until": leaseDeadline()})
		if r.Error != nil {
			return false, classifyStorageError(r.Error)
		}
		if r.RowsAffected == 1 {
			return false, nil
		}
	}
	var row struct{ Stopped bool }
	r := activeTurn(db, l).Select("stop_requested_at IS NOT NULL AS stopped").Limit(1).Find(&row)
	if r.Error != nil {
		return false, classifyStorageError(r.Error)
	}
	if r.RowsAffected != 1 {
		return false, chat.ErrTurnConflict
	}
	return row.Stopped, nil
}
func clearLease(t *model.ChatTurn) {
	t.WorkerID = ""
	t.LeaseToken = ""
	t.LeaseUntil = nil
	t.HeartbeatAt = nil
	t.StopRequestedAt = nil
}

// RequestStop is serialized against the final conditional UPDATE and never
// touches the session row, so it cannot invert the session/turn lock order.
func (s *ChatStore) RequestStop(ctx context.Context, owner, request, execution string) error {
	// A stop can reach another instance before the POST transaction commits.
	// Retry only the conditional stop, never a generation. A different execution
	// cannot be stopped, even if it becomes visible during the wait.
	for attempt := 0; ; attempt++ {
		err := s.markStop(ctx, owner, request, execution)
		if attempt >= 4 || !errors.Is(err, ErrNotFound) && !errors.Is(err, chat.ErrExecutionConflict) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(50<<attempt) * time.Millisecond):
		}
	}
}
func (s *ChatStore) markStop(ctx context.Context, owner, request, execution string) error {
	db := s.db.WithContext(ctx)
	r := db.Model(&model.ChatTurn{}).Where("user_name=? AND request_id=? AND execution_id=? AND status=? AND stop_requested_at IS NULL AND lease_until>UTC_TIMESTAMP(3)", owner, request, execution, model.ChatProcessing).UpdateColumn("stop_requested_at", gorm.Expr("UTC_TIMESTAMP(3)"))
	if r.Error != nil {
		return classifyStorageError(r.Error)
	}
	if r.RowsAffected == 1 {
		return nil
	}
	t, err := findTurn(db, owner, request)
	if err != nil {
		return classifyStorageError(err)
	}
	if t.ExecutionID != execution || (t.Status == model.ChatProcessing && t.StopRequestedAt == nil) {
		return chat.ErrExecutionConflict
	}
	return nil
}
