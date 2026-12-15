package rabbitmq

import (
	"GopherAI/model"
	"context"
	"encoding/json"

	"gorm.io/gorm"
)

// messageMQParam 是外部生产者写入 Message 队列的消息体。
type messageMQParam struct {
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
	UserName  string `json:"user_name"`
	IsUser    bool   `json:"is_user"`
	ImageID   string `json:"image_id,omitempty"`
}

func storeMessage(ctx context.Context, db *gorm.DB, body []byte) error {
	var param messageMQParam
	err := json.Unmarshal(body, &param)
	if err != nil {
		return err
	}
	newMsg := &model.Message{
		SessionID: param.SessionID,
		Content:   param.Content,
		UserName:  param.UserName,
		IsUser:    param.IsUser,
		ImageID:   param.ImageID,
	}
	return db.WithContext(ctx).Create(newMsg).Error
}
