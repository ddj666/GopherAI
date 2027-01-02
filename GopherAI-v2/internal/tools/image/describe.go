package image

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	modelusage "GopherAI/internal/llm"
	"GopherAI/internal/textutil"

	"context"
	"errors"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const describeImagePrompt = "请客观描述这张图片的主要内容、文字和关键细节，200 字以内，只输出描述正文。"
const maxImageDescriptionRunes = 600

// NewDescriber 用统一模型入口创建图片描述器，供图片资产和 describe_image 工具使用。
func NewDescriber(provider modelusage.ModelProvider) func(context.Context, string) (string, error) {
	return func(ctx context.Context, dataURL string) (string, error) {
		chat, err := provider.NewChatModel(ctx)
		if err != nil {
			return "", err
		}
		return Describe(ctx, chat, dataURL)
	}
}

// Describe 让视觉模型描述一张图片，返回截断后的描述正文。
func Describe(ctx context.Context, chat model.ToolCallingChatModel, dataURL string) (string, error) {
	message := schema.UserMessage(describeImagePrompt)
	message.MultiContent = []schema.ChatMessagePart{
		{Type: schema.ChatMessagePartTypeText, Text: describeImagePrompt},
		{Type: schema.ChatMessagePartTypeImageURL, ImageURL: &schema.ChatMessageImageURL{URL: dataURL}},
	}
	message.Content = ""
	reply, err := modelusage.Generate(ctx, metrics.ImageDescription, modelusage.Manage(chat, budget.Admit), []*schema.Message{message})
	if err != nil {
		return "", err
	}
	if len(reply.ToolCalls) > 0 || modelusage.IncompleteReply(reply) {
		return "", errors.New("incomplete image description")
	}
	description := strings.TrimSpace(reply.Content)
	if description == "" {
		return "", errors.New("empty image description")
	}
	description, _ = textutil.TruncateRunes(description, maxImageDescriptionRunes, false)
	return description, nil
}
