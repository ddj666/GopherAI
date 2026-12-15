package deepseek

import (
	"GopherAI/config"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
)

func NewChatModel(ctx context.Context) (model.ToolCallingChatModel, error) {
	key := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	if key == "" {
		key = strings.TrimSpace(config.GetConfig().DeepSeekConfig.APIKey)
	}
	if key == "" {
		return nil, fmt.Errorf("DeepSeek API key is not configured")
	}
	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL:     "https://api.deepseek.com",
		Model:       "deepseek-flash",
		APIKey:      key,
		ExtraFields: map[string]any{"thinking": map[string]string{"type": "disabled"}},
	})
}
