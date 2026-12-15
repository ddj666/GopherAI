package utils

import (
	"GopherAI/internal/domain/identity"
	"GopherAI/internal/textutil"
	"GopherAI/model"
	"crypto/md5"
	"encoding/hex"

	"github.com/cloudwego/eino/schema"
)

// IsUUID 检查字符串是否是规范形式的 UUID（Parse 后回写一致，排除 nil）。
func IsUUID(value string) bool { return identity.IsUUID(value) }

func TruncateRunes(text string, limit int, ellipsis bool) (string, bool) {
	return textutil.TruncateRunes(text, limit, ellipsis)
}

// MD5 MD5加密
func MD5(str string) string {
	m := md5.New()
	m.Write([]byte(str))
	return hex.EncodeToString(m.Sum(nil))
}

// 将数据库消息转换为 schema 消息（供 AI 使用）
func ConvertToSchemaMessages(msgs []*model.Message) []*schema.Message {
	schemaMsgs := make([]*schema.Message, 0, len(msgs))
	for _, m := range msgs {
		role := schema.Assistant
		if m.IsUser {
			role = schema.User
		}
		schemaMsgs = append(schemaMsgs, &schema.Message{
			Role:    role,
			Content: m.Content,
		})
	}
	return schemaMsgs
}
