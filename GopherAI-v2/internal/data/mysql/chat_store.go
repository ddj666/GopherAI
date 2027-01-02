package mysql

import (
	"GopherAI/model"
	"context"

	"gorm.io/gorm"
)

// ErrNotFound 是数据层的「记录不存在」，应用层用它区分 404 和其他错误。
var ErrNotFound = gorm.ErrRecordNotFound

// ChatStore 是聊天编排需要的问答、会话、历史和图片数据入口。
// 应用层通过自己声明的接口注入它，不再直接持有 *gorm.DB。
type ChatStore struct {
	db       *gorm.DB
	maxTurns int
}

func NewLimitedChatStore(db *gorm.DB, maxTurns int) *ChatStore {
	return &ChatStore{db: db, maxTurns: maxTurns}
}

func NewChatStore(db *gorm.DB) *ChatStore { return &ChatStore{db: db} }

// RenameSession 读取会话后只改标题，不动 updated_at，避免会话在列表里跳位。
func (s *ChatStore) RenameSession(ctx context.Context, userName, sessionID, title string) (model.Session, error) {
	db := s.db.WithContext(ctx)
	var conversation model.Session
	if err := db.Where("id = ? AND user_name = ?", sessionID, userName).Take(&conversation).Error; err != nil {
		return model.Session{}, ErrNotFound
	}
	if err := db.Model(&model.Session{}).Where("id = ? AND user_name = ?", sessionID, userName).
		UpdateColumns(map[string]any{"title": title, "title_manually_set": true}).Error; err != nil {
		return model.Session{}, err
	}
	return conversation, nil
}
