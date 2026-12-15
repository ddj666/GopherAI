package session

import (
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
