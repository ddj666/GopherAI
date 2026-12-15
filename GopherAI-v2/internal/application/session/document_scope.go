package session

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"context"
)

var ErrInvalidDocumentScope = mysqlstore.ErrInvalidDocumentScope

type DocumentScopeRequest = mysqlstore.DocumentScopeRequest
type DocumentScope = mysqlstore.DocumentScope

func (s *Service) GetDocumentScope(ctx context.Context, username, sessionID string) (DocumentScope, error) {
	return s.store.GetDocumentScope(ctx, username, sessionID)
}

func (s *Service) SaveDocumentScope(ctx context.Context, username, sessionID string, req DocumentScopeRequest) (DocumentScope, error) {
	return s.store.SaveDocumentScope(ctx, username, sessionID, req)
}
