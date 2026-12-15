package prompt

import (
	"strings"
	"testing"

	"GopherAI/model"

	"github.com/cloudwego/eino/schema"
)

func TestMarkOmittedImagesMarksEarlierImagesOnly(t *testing.T) {
	history := []*model.Message{
		{IsUser: true, Content: "第一张图", ImageID: "a"},
		{IsUser: false, Content: "回答一"},
		{IsUser: true, Content: "第二张图", ImageID: "b"},
	}
	prompt := []*schema.Message{
		schema.UserMessage("第一张图"),
		schema.AssistantMessage("回答一", nil),
		schema.UserMessage("第二张图"),
	}
	// 本次实际发送的是第二张图。
	markOmittedImages(history, prompt, 2)
	if !strings.HasSuffix(prompt[0].Content, omittedImageMarker("a")) {
		t.Fatalf("first image message = %q, want the omitted marker", prompt[0].Content)
	}
	if strings.Contains(prompt[1].Content, imageOmittedMarkerPrefix) {
		t.Fatalf("assistant message must not be marked: %q", prompt[1].Content)
	}
	if strings.Contains(prompt[2].Content, imageOmittedMarkerPrefix) {
		t.Fatalf("attached message must not be marked: %q", prompt[2].Content)
	}
}

func TestMarkOmittedImagesImageOnlyMessage(t *testing.T) {
	history := []*model.Message{{IsUser: true, ImageID: "a"}}
	prompt := []*schema.Message{schema.UserMessage("")}
	markOmittedImages(history, prompt, -1)
	if prompt[0].Content != omittedImageMarker("a") {
		t.Fatalf("content = %q, want just the marker", prompt[0].Content)
	}
}
