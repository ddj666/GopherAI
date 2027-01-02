package model

import "time"

// ImageAsset 保存一张聊天图片的模型描述和来源信息。
// parent_id 记录派生来源图片：原图上传为空，后续裁剪或生成图可指向父图。
type ImageAsset struct {
	ImageID     string `gorm:"primaryKey;size:36"`
	UserName    string `gorm:"size:64;not null;index"`
	Description string `gorm:"type:mediumtext"`
	ParentID    string `gorm:"size:36;index"`
	TurnID      uint   `gorm:"index"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
