package session

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/domain/document"
	"GopherAI/model"
	"context"
)

// Store 是会话列表、标题和资料范围的数据接口，由数据层实现。
type Store interface {
	ListSavedSessions(ctx context.Context, userName string, before *string) (SessionPage, error)
	RenameSession(ctx context.Context, userName, sessionID, title string) (model.Session, error)
	GetDocumentScope(ctx context.Context, username, sessionID string) (DocumentScope, error)
	SaveDocumentScope(ctx context.Context, username, sessionID string, req DocumentScopeRequest) (DocumentScope, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

var ErrInvalidSessionCursor = mysqlstore.ErrInvalidSessionCursor

type SessionPage = mysqlstore.SessionPage

func (s *Service) ListSavedSessions(ctx context.Context, userName string, before *string) (SessionPage, error) {
	return s.store.ListSavedSessions(ctx, userName, before)
}

var ErrInvalidDocumentScope = mysqlstore.ErrInvalidDocumentScope

type ScopeConflict = mysqlstore.ScopeConflict
type DocumentScopeRequest = document.DocumentScopeRequest
type DocumentScope = mysqlstore.DocumentScope

func (s *Service) GetDocumentScope(ctx context.Context, username, sessionID string) (DocumentScope, error) {
	return s.store.GetDocumentScope(ctx, username, sessionID)
}

func (s *Service) SaveDocumentScope(ctx context.Context, username, sessionID string, req DocumentScopeRequest) (DocumentScope, error) {
	return s.store.SaveDocumentScope(ctx, username, sessionID, req)
}
