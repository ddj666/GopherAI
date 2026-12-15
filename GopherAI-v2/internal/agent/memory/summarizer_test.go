package memory

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func newTestChatModel(t *testing.T, reply string, requests chan []byte) model.ToolCallingChatModel {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "application/json")
		content, _ := json.Marshal(reply)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":`+string(content)+`},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	chatModel, err := openai.NewChatModel(t.Context(), &openai.ChatModelConfig{
		APIKey: "test", BaseURL: server.URL, Model: "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	return chatModel
}

func TestSummarizeWithSendsInstructionsAndTranscript(t *testing.T) {
	requests := make(chan []byte, 1)
	chatModel := newTestChatModel(t, `{"summary":"用户问过杭州天气。","memories":[]}`, requests)

	summary, err := summarizeWith(t.Context(), chatModel, "旧摘要", []*schema.Message{
		schema.UserMessage("杭州天气怎么样？"),
		schema.AssistantMessage("晴。", nil),
	})
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	if summary.Summary != "用户问过杭州天气。" {
		t.Fatalf("unexpected summary %q", summary.Summary)
	}

	var request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(<-requests, &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
		t.Fatalf("expected system and user messages, got %+v", request.Messages)
	}
	if !strings.Contains(request.Messages[0].Content, "不要写引用编号") {
		t.Fatalf("system message misses the citation rule: %q", request.Messages[0].Content)
	}
	if !strings.Contains(request.Messages[0].Content, "expand_turn") {
		t.Fatalf("system message must point at expand_turn for details: %q", request.Messages[0].Content)
	}
	for _, want := range []string{"旧摘要", "用户：杭州天气怎么样？", "助手：晴。"} {
		if !strings.Contains(request.Messages[1].Content, want) {
			t.Fatalf("user message misses %q: %q", want, request.Messages[1].Content)
		}
	}
}

func TestSummarizeWithRejectsEmptyHistory(t *testing.T) {
	chatModel := newTestChatModel(t, "摘要", make(chan []byte, 1))
	if _, err := summarizeWith(t.Context(), chatModel, "", []*schema.Message{schema.UserMessage("  ")}); err == nil {
		t.Fatal("expected an error for an empty history")
	}
}

func TestSummarizeWithRejectsIncompleteReply(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"半句"},"finish_reason":"length"}]}`)
	}))
	defer server.Close()
	chatModel, err := openai.NewChatModel(t.Context(), &openai.ChatModelConfig{
		APIKey: "test", BaseURL: server.URL, Model: "deepseek-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := summarizeWith(t.Context(), chatModel, "", []*schema.Message{schema.UserMessage("问题")}); err == nil {
		t.Fatal("expected an error for a truncated summary")
	}
}
