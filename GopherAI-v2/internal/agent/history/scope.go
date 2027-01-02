package history

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
)

type Scope = chat.HistoryScope

func AllowsAssistant(s Scope, entry *model.PromptHistory) bool {
	return entry.TrackedDocuments && s.AllowsDocuments(entry.ContextDocumentIDs)
}

// AllowsSummary 表示当前请求的上下文能否使用这份摘要：摘要必须早于当前问题，内容涉及的资料仍在范围内；
// 重试旧问题时只接受在问题创建之前写入的摘要，避免使用后来的对话信息。
func AllowsSummary(s Scope, summary model.SessionSummary) bool {
	return summary.Content != "" && summary.UpToTurn < s.QuestionID &&
		s.AllowsDocuments(summary.DocumentIDs) &&
		(!s.Retry || (!summary.UpdatedAt.IsZero() && summary.UpdatedAt.Before(s.QuestionCreatedAt)))
}

// OutOfScopeSummary 表示已有摘要依赖了当前范围之外的资料，这份摘要不能再进入上下文。
func OutOfScopeSummary(s Scope, summary model.SessionSummary) bool {
	return summary.Content != "" && !s.AllowsDocuments(summary.DocumentIDs)
}

// NeedsSummaryRebuild 表示资料范围变化让已有摘要失效，需要按当前允许读取的历史重建。
func NeedsSummaryRebuild(s Scope, summary model.SessionSummary) bool {
	return s.CanRefreshSummary() && OutOfScopeSummary(s, summary)
}
