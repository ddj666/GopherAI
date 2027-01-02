package memory

import (
	"context"

	"github.com/cloudwego/eino/schema"
)

// SummarySourceID 标记摘要输入里用户消息的来源编号，用于核对候选事项的原话。
const SummarySourceID = "memory_source_message_id"

// MemoryCandidate 是摘要模型返回的一条候选事项，通过原话核对后才写入存储。
type MemoryCandidate struct {
	Kind            string `json:"kind"`
	Key             string `json:"key"`
	Content         string `json:"content"`
	SourceMessageID uint   `json:"sourceMessageId"`
}

// StructuredSummary 是一次摘要生成的结果：会话摘要正文和候选事项。
type StructuredSummary struct {
	Summary  string            `json:"summary"`
	Memories []MemoryCandidate `json:"memories"`
}

// Summarizer 生成一次结构化摘要；资料范围变化后的重建和增量更新都复用它。
type Summarizer func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error)
