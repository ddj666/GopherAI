package session

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"context"
)

var ErrInvalidSessionCursor = mysqlstore.ErrInvalidSessionCursor

type SessionPage = mysqlstore.SessionPage

func (s *Service) ListSavedSessions(ctx context.Context, userName string, before *string) (SessionPage, error) {
	return s.store.ListSavedSessions(ctx, userName, before)
}
