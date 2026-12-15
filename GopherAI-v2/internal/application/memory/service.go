package memory

import (
	memorypolicy "GopherAI/internal/domain/memory"
	"GopherAI/model"
	"context"
)

var ErrInvalidMemory = memorypolicy.ErrInvalidMemory

type MemoryInput = memorypolicy.Input

// Store 是会话记忆的数据接口，由数据层实现。
// 记忆的归属校验、上限和摘要失效都在实现的事务里完成。
type Store interface {
	List(ctx context.Context, owner, sessionID string) ([]model.SessionMemory, error)
	Save(ctx context.Context, owner, sessionID string, id uint, desired MemoryInput) (model.SessionMemory, error)
	Delete(ctx context.Context, owner, sessionID string, id uint) error
}

// Notifier 用于删除记忆后立即唤醒后台清理；任务本身以数据库为准。
type Notifier interface{ Wake() }

type Service struct {
	store   Store
	cleanup Notifier
}

func NewService(store Store) *Service { return &Service{store: store} }

// UseCleanup 在删除记忆后通知后台清理历史快照。
func (s *Service) UseCleanup(notifier Notifier) *Service {
	s.cleanup = notifier
	return s
}

func (s *Service) ListMemories(ctx context.Context, owner, sessionID string) ([]model.SessionMemory, error) {
	return s.store.List(ctx, owner, sessionID)
}

func (s *Service) SaveMemory(ctx context.Context, owner, sessionID string, id uint, desired MemoryInput) (model.SessionMemory, error) {
	return s.store.Save(ctx, owner, sessionID, id, desired)
}

func (s *Service) DeleteMemory(ctx context.Context, owner, sessionID string, id uint) error {
	// 删除事务提交后立即返回，历史快照由后台任务分批清理。
	if err := s.store.Delete(ctx, owner, sessionID, id); err != nil {
		return err
	}
	if s.cleanup != nil {
		s.cleanup.Wake()
	}
	return nil
}
