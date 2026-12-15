package history

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"context"
)

var (
	ErrInvalidHistoryCursor = mysqlstore.ErrInvalidHistoryCursor
	ErrInvalidHistorySearch = mysqlstore.ErrInvalidHistorySearch
)

type HistoryRefresh = mysqlstore.HistoryRefresh
type HistoryPage = mysqlstore.HistoryPage
type SearchPage = mysqlstore.HistorySearchPage

// Store 是聊天历史分页和搜索的数据接口，由数据层实现。
type Store interface {
	SavedHistory(ctx context.Context, userName, sessionID string, before *string, refresh *HistoryRefresh) (HistoryPage, error)
	SavedHistoryWindow(ctx context.Context, userName, sessionID string, around uint, after string) (HistoryPage, error)
	SearchHistory(ctx context.Context, userName, keywords, before string, limit int) (SearchPage, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) SavedHistory(ctx context.Context, userName, sessionID string, before *string, refresh *HistoryRefresh) (HistoryPage, error) {
	return s.store.SavedHistory(ctx, userName, sessionID, before, refresh)
}
