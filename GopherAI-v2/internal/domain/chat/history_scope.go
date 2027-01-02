package chat

import (
	"slices"
	"time"
)

type HistoryScope struct {
	UserName          string
	SessionID         string
	QuestionID        uint
	QuestionCreatedAt time.Time
	DocumentIDs       []uint
	Retry             bool
	ReadOnlySummary   bool // Temporary evidence filters must not update the session summary.
	ExpandBefore      uint
}

func (s HistoryScope) AllowsDocuments(ids []uint) bool {
	for _, id := range ids {
		if !slices.Contains(s.DocumentIDs, id) {
			return false
		}
	}
	return true
}

// CanRefreshSummary 表示当前请求能否更新会话摘要。重试旧问题只读历史，不写摘要。
func (s HistoryScope) CanRefreshSummary() bool {
	return !s.Retry && !s.ReadOnlySummary
}

func (s HistoryScope) AllowsExpandedTurn(turnID uint) bool {
	return turnID > 0 && s.ExpandBefore > 0 && turnID < s.ExpandBefore && turnID < s.QuestionID
}
