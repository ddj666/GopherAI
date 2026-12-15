package chat

import (
	"GopherAI/common/chatimage"
	agentmemory "GopherAI/internal/agent/memory"
	"GopherAI/internal/agent/prompt"
	"GopherAI/internal/llm"
	"os"
)

// ContextStore 是上下文构建和会话摘要需要的数据能力，由数据层实现。
type ContextStore interface {
	prompt.Store
	agentmemory.Store
}

// NewContextBuilder 创建上下文构建器和后台摘要管理器。
// 模型实例由统一入口在每次摘要调用时创建，便于替换为模拟模型。
func NewContextBuilder(store ContextStore, models llm.ModelProvider) (*prompt.Builder, *agentmemory.Manager) {
	// 摘要故障注入默认关闭：只有设置了开关文件路径且文件存在时才会让摘要模型调用失败。
	summarizer := agentmemory.WithFailureInjection(agentmemory.NewSummarizer(models), os.Getenv(agentmemory.FailureInjectionEnv))
	memories := agentmemory.New(store, summarizer)
	return prompt.New(store, memories, chatimage.DataURL), memories
}
