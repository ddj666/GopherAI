package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/memory"
	"GopherAI/model"
	"context"
	"time"

	"gorm.io/gorm"
)

// PromptStore 是模型上下文和会话摘要需要的数据入口。
// 上下文构建、摘要刷新和结构化记忆都通过它读取，应用层不再直接持有 GORM。
type PromptStore struct{ db *gorm.DB }

func NewPromptStore(db *gorm.DB) *PromptStore { return &PromptStore{db: db} }

func (s *PromptStore) Recent(ctx context.Context, scope chat.HistoryScope, turns int) ([]model.PromptHistory, error) {
	return RecentPromptHistory(s.db.WithContext(ctx), scope.SessionID, scope.UserName, scope.QuestionID, turns)
}

func (s *PromptStore) Overflow(ctx context.Context, scope chat.HistoryScope, after, before uint, limit int, newest bool) ([]model.PromptHistory, error) {
	return OverflowPromptRows(s.db.WithContext(ctx), scope.UserName, scope.SessionID, after, before, scope.QuestionID, limit, newest)
}

func (s *PromptStore) TurnRows(ctx context.Context, scope chat.HistoryScope, turn uint) ([]model.PromptHistory, error) {
	return PromptTurnRows(s.db.WithContext(ctx), scope.UserName, scope.SessionID, scope.QuestionID, turn)
}

func (s *PromptStore) ResolveOrdinal(ctx context.Context, scope chat.HistoryScope, ordinal uint) (uint, error) {
	return ResolvePromptTurnOrdinal(s.db.WithContext(ctx), scope.UserName, scope.SessionID, scope.QuestionID, ordinal)
}

func (s *PromptStore) SearchEarlier(ctx context.Context, scope chat.HistoryScope, terms []string) ([]model.PromptHistory, error) {
	return SearchPromptHistory(s.db.WithContext(ctx), scope.UserName, scope.SessionID, scope.QuestionID, scope.ExpandBefore, scope.DocumentIDs, terms)
}

func (s *PromptStore) LoadSummary(ctx context.Context, scope chat.HistoryScope) (model.SessionSummary, error) {
	return LoadSummary(s.db.WithContext(ctx), scope.SessionID, scope.UserName)
}

func (s *PromptStore) LastPromptTokens(ctx context.Context, scope chat.HistoryScope, samples int) int {
	return LastPromptTokens(s.db.WithContext(ctx), scope.SessionID, scope.UserName, samples)
}

func (s *PromptStore) Prepare(ctx context.Context, scope chat.HistoryScope, summary model.SessionSummary) (memory.Version, []string, error) {
	return PrepareMemorySummary(s.db.WithContext(ctx), scope.UserName, scope.SessionID, summary)
}

func (s *PromptStore) Save(ctx context.Context, summary model.SessionSummary, version memory.Version, candidates []memory.Input, mode memory.SummaryMode) error {
	return SaveStructuredSummary(s.db.WithContext(ctx), summary, version, candidates, mode)
}

func (s *PromptStore) RecordAttempt(ctx context.Context, scope chat.HistoryScope, version memory.Version, attemptedAt time.Time) error {
	return RecordSummaryAttempt(s.db.WithContext(ctx), scope.UserName, scope.SessionID, version, attemptedAt)
}

func (s *PromptStore) PromptMemories(ctx context.Context, scope chat.HistoryScope, question model.Message) ([]model.SessionMemory, uint64, error) {
	return PromptMemories(ctx, s.db, scope.UserName, question, scope.Retry)
}

func (s *PromptStore) MemoryGroupStates(ctx context.Context, scope chat.HistoryScope, groupIDs []string) (map[string]string, uint64, error) {
	return MemoryGroupStates(ctx, s.db, scope.UserName, scope.SessionID, groupIDs)
}

func (s *PromptStore) MemoryGroupIDs(ctx context.Context, scope chat.HistoryScope, ids []uint) (map[uint]string, error) {
	return MemoryGroupIDs(ctx, s.db, scope.UserName, scope.SessionID, ids)
}
