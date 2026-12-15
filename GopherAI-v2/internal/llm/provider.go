package llm

import (
	"context"

	"github.com/cloudwego/eino/components/model"
)

// ModelProvider 是项目唯一的模型创建入口。
// 聊天、摘要和图片描述都通过它取模型实例，替换供应商时只改装配处。
type ModelProvider interface {
	NewChatModel(ctx context.Context) (model.ToolCallingChatModel, error)
}

// ProviderFunc 让普通函数直接作为 ModelProvider 使用。
type ProviderFunc func(ctx context.Context) (model.ToolCallingChatModel, error)

func (f ProviderFunc) NewChatModel(ctx context.Context) (model.ToolCallingChatModel, error) {
	return f(ctx)
}
