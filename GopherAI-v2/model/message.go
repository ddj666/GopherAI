package model

import (
	"time"
)

type Message struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionID string    `gorm:"index;not null;type:varchar(36)" json:"session_id"`
	UserName  string    `gorm:"type:varchar(50)" json:"username"`
	Content   string    `gorm:"type:mediumtext" json:"content"`
	ImageID   string    `gorm:"type:varchar(36)" json:"imageId,omitempty"`
	IsUser    bool      `gorm:"not null;" json:"is_user"`
	CreatedAt time.Time `json:"created_at"`
	ImageDimensions
}

type History struct {
	IsUser  bool   `json:"is_user"`
	Content string `json:"content"`
	ImageID string `json:"imageId,omitempty"`
	ImageDimensions
}
