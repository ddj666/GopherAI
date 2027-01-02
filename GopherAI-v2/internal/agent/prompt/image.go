package prompt

import (
	"GopherAI/model"
	"github.com/cloudwego/eino/schema"
	"strings"
)

func attachPromptImage(message *schema.Message, url string) {
	// A multipart OpenAI message stores its text in the first part.
	message.MultiContent = []schema.ChatMessagePart{
		{Type: schema.ChatMessagePartTypeText, Text: message.Content},
		{Type: schema.ChatMessagePartTypeImageURL, ImageURL: &schema.ChatMessageImageURL{URL: url}},
	}
	message.Content = ""
}

// markOmittedImages 给窗口里没有随本次请求发送的图片补标注。
// 只有最近一张仍存在的图会被 attachPromptImage 发送，更早的图只剩 image_id；
// attached 是本次实际附图的 prompt 下标，-1 表示没有附图。
func markOmittedImages(history []*model.Message, prompt []*schema.Message, attached int) {
	for i := range prompt {
		if i == attached || !history[i].IsUser || history[i].ImageID == "" {
			continue
		}
		prompt[i].Content = strings.TrimSpace(prompt[i].Content + omittedImageMarker(history[i].ImageID))
	}
}

const imageOmittedMarkerPrefix = "（带图片，图片未包含在本次上下文，imageId="

// omittedImageMarker 渲染窗口内未附带图片的标注，带上 imageId 供 describe_image 查询。
func omittedImageMarker(imageID string) string {
	return imageOmittedMarkerPrefix + imageID + "）"
}
