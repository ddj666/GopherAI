package model

import "time"

type ImageDimensions struct {
	ImageWidth  int `json:"imageWidth,omitempty"`
	ImageHeight int `json:"imageHeight,omitempty"`
}

type ChatImage struct {
	ID              string    `gorm:"primaryKey;size:36"`
	UserName        string    `gorm:"size:64;not null"`
	Status          string    `gorm:"size:16;not null;index:idx_chat_image_expiry,priority:1"`
	ExpiresAt       time.Time `gorm:"not null;index:idx_chat_image_expiry,priority:2"`
	DeleteAttempts  uint      `gorm:"not null;default:0"`
	NextRetryAt     *time.Time
	LastDeleteError string `gorm:"size:32"`
	ImageDimensions
}
