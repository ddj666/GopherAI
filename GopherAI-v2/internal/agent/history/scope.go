package history

import (
	"GopherAI/model"
	"slices"
	"time"
)

type Scope struct {
	UserName          string
	SessionID         string
	QuestionID        uint
	QuestionCreatedAt time.Time
	DocumentIDs       []uint
	Retry             bool
	ExpandBefore      uint
}

func (s Scope) AllowsDocuments(ids []uint) bool {
	for _, id := range ids {
		if !slices.Contains(s.DocumentIDs, id) {
			return false
		}
	}
	return true
}

func (s Scope) AllowsAssistant(entry *model.PromptHistory) bool {
	return entry.TrackedDocuments && s.AllowsDocuments(entry.ContextDocumentIDs)
}

// AllowsSummary 表示当前请求的上下文能否使用这份摘要：摘要必须早于当前问题，内容涉及的资料仍在范围内；
// 重试旧问题时只接受在问题创建之前写入的摘要，避免使用后来的对话信息。
func (s Scope) AllowsSummary(summary model.SessionSummary) bool {
	return summary.Content != "" && summary.UpToTurn < s.QuestionID &&
		s.AllowsDocuments(summary.DocumentIDs) &&
		(!s.Retry || (!summary.UpdatedAt.IsZero() && summary.UpdatedAt.Before(s.QuestionCreatedAt)))
}

// CanRefreshSummary 表示当前请求能否更新会话摘要。重试旧问题只读历史，不写摘要。
func (s Scope) CanRefreshSummary() bool {
	return !s.Retry
}

// OutOfScopeSummary 表示已有摘要依赖了当前范围之外的资料，这份摘要不能再进入上下文。
func (s Scope) OutOfScopeSummary(summary model.SessionSummary) bool {
	return summary.Content != "" && !s.AllowsDocuments(summary.DocumentIDs)
}

// NeedsSummaryRebuild 表示资料范围变化让已有摘要失效，需要按当前允许读取的历史重建。
func (s Scope) NeedsSummaryRebuild(summary model.SessionSummary) bool {
	return s.CanRefreshSummary() && s.OutOfScopeSummary(summary)
}

func (s Scope) AllowsExpandedTurn(turnID uint) bool {
	return turnID > 0 && s.ExpandBefore > 0 && turnID < s.ExpandBefore && turnID < s.QuestionID
}
