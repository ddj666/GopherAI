package mysql

import (
	"GopherAI/model"
	"errors"
	"gorm.io/gorm"
	"os"
	"time"
)

const ImagePending = "pending"
const attached = "attached"

func attachChatImage(tx *gorm.DB, owner, id string, imageExists func(string, string) error) (model.ImageDimensions, error) {
	now := time.Now().UTC()
	target := tx.Model(&model.ChatImage{}).Where("id = ? AND user_name = ?", id, owner)
	if err := target.Where("status = ? AND expires_at > ?", ImagePending, now).
		Update("status", attached).Error; err != nil {
		return model.ImageDimensions{}, err
	}

	var record model.ChatImage
	err := tx.Where("id = ? AND user_name = ?", id, owner).Take(&record).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return model.ImageDimensions{}, err
	}
	if err == nil && record.Status != attached {
		return model.ImageDimensions{}, os.ErrNotExist
	}

	if err := imageExists(owner, id); err != nil {
		return model.ImageDimensions{}, err
	}
	return record.ImageDimensions, nil
}
