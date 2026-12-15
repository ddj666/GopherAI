package mysql

import (
	"GopherAI/model"
	"context"

	"gorm.io/gorm/clause"
)

// ReadHistoryImage 返回本会话中当前问题之前最早的一张同编号历史图片所在消息，用于图片描述归属。
func (s *ChatStore) ReadHistoryImage(ctx context.Context, owner, sessionID, imageID string, before uint) (uint, error) {
	var source model.Message
	err := historyQuery(s.db.WithContext(ctx), sessionID, owner, before).Select("m.id").
		Where("m.is_user = ? AND m.image_id = ?", true, imageID).
		Order("m.id DESC").Take(&source).Error
	return source.ID, err
}

func (s *ChatStore) ReadImageAsset(ctx context.Context, owner, imageID string) (model.ImageAsset, error) {
	var asset model.ImageAsset
	err := s.db.WithContext(ctx).Where("image_id = ? AND user_name = ?", imageID, owner).Take(&asset).Error
	return asset, err
}

func (s *ChatStore) SaveImageAsset(ctx context.Context, asset model.ImageAsset) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "image_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"description", "turn_id", "updated_at"}),
	}).Create(&asset).Error
}
