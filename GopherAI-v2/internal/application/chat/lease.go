package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"errors"
	"log"
	"time"
)

// One ticker per live request. The join keeps background reads out of
// shutdown and no mutable turn data is shared with the finalizer.
func (s *Service) watchLease(g *Generation, t model.ChatTurn) func() {
	l := chat.Lease{Owner: t.UserName, RequestID: t.RequestID, ExecutionID: t.ExecutionID, WorkerID: t.WorkerID, Token: t.LeaseToken}
	ctx, cancel := context.WithCancel(g.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		last := time.Now()
		ticker := time.NewTicker(chat.StopCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				renew := now.Sub(last) >= chat.RenewInterval
				check, finish := context.WithTimeout(ctx, chat.MaintenanceTimeout)
				stop, err := s.store.MaintainTurn(check, l, renew)
				finish()
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					if errors.Is(err, chat.ErrTurnConflict) || time.Since(last) >= chat.LeaseDuration-chat.MaintenanceTimeout {
						log.Printf("turn_lease_lost execution=%s", l.ExecutionID)
						g.loseLease()
						return
					}
					log.Printf("turn_lease_check_failed execution=%s", l.ExecutionID)
					continue
				}
				if stop {
					g.stop()
					return
				}
				if renew {
					last = now
					log.Printf("turn_lease_renewed execution=%s", l.ExecutionID)
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}
