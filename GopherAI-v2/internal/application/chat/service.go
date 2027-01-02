package chat

import (
	"GopherAI/internal/agent/prompt"
	documentapp "GopherAI/internal/application/document"
	imageapp "GopherAI/internal/application/image"
	"GopherAI/internal/llm"
	"context"
)

// Service 编排一次问答：准备问答事务、构建上下文、执行 Agent、保存结果。
type Service struct {
	store       TurnStore
	documents   *documentapp.Service
	images      *imageapp.Service
	generations *GenerationManager
	context     *prompt.Builder
	weather     func(context.Context, string) (string, error)
	models      llm.ModelProvider
}

// NewService 通过接口注入问答存储、文档服务、图片服务和统一模型入口。
func NewService(store TurnStore, documents *documentapp.Service, images *imageapp.Service, generations *GenerationManager, builder *prompt.Builder, models llm.ModelProvider, weather func(context.Context, string) (string, error)) *Service {
	return &Service{
		store: store, documents: documents, images: images, generations: generations, context: builder,
		models: models, weather: weather,
	}
}
