package prompt

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
)

func TestImagePromptContainsTextAndImageParts(t *testing.T) {
	const question = "读出图片里的订单号。"
	const imageURL = "data:image/png;base64,dGVzdA=="
	requests := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"PX-123456"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	model, err := openai.NewChatModel(t.Context(), &openai.ChatModelConfig{
		APIKey: "test", BaseURL: server.URL, Model: "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	message := schema.UserMessage(question)
	attachPromptImage(message, imageURL)
	if _, err := model.Generate(t.Context(), []*schema.Message{message}); err != nil {
		t.Fatalf("could not send image prompt: %v", err)
	}

	var request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(<-requests, &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Messages) != 1 || request.Messages[0].Role != "user" {
		t.Fatalf("expected a user message, got %+v", request.Messages)
	}
	parts := request.Messages[0].Content
	if len(parts) != 2 || parts[0].Type != "text" || parts[0].Text != question ||
		parts[1].Type != "image_url" || parts[1].ImageURL.URL != imageURL {
		t.Fatalf("expected text and image in the same content array, got %+v", parts)
	}
}
