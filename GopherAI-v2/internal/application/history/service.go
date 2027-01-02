package history

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"context"
)

var (
	ErrHistoryTargetNotFound = mysqlstore.ErrHistoryTargetNotFound
	ErrInvalidHistoryCursor  = mysqlstore.ErrInvalidHistoryCursor
	ErrInvalidHistorySearch  = mysqlstore.ErrInvalidHistorySearch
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
