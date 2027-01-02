package deepseek

import (
	"GopherAI/config"
	"GopherAI/internal/llm/observation"
	"context"
	"fmt"
	"net/http"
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
	settings := config.AgentSettings()
	transport := http.DefaultTransport
	if settings.PrefixCache.Observe() {
		transport = usageTransport{transport}
	} else if config.ModelPricing().Enabled {
		transport = countsTransport{transport}
	} else {
		transport = sdkTransport{transport}
	}
	if settings.Model.RetryEnabled {
		transport = observation.RetryAfterTransport{Base: transport}
	}
	client := &http.Client{Transport: transport}
	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		HTTPClient:  client,
		BaseURL:     "https://api.deepseek.com",
		Model:       config.ChatModel,
		APIKey:      key,
		ExtraFields: map[string]any{"thinking": map[string]string{"type": "disabled"}},
	})
}
