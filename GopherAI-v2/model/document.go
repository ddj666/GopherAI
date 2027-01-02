package model

import (
	"GopherAI/internal/domain/chat"
	"time"

	"gorm.io/gorm"
)

type Document struct {
	ID         uint   `gorm:"primaryKey"`
	UserID     int64  `gorm:"not null;index"`
	FileName   string `gorm:"size:255;not null"`
	Content    string `gorm:"type:mediumtext;not null"`
	SizeBytes  int    `gorm:"not null;default:0"`
	UpdatedAt  time.Time
	UploadedAt *time.Time     `gorm:"type:datetime(3)"`
	DeletedAt  gorm.DeletedAt `gorm:"index"`
	PurgedAt   *time.Time
}

type SessionDocument struct {
	SessionID  string `gorm:"primaryKey;size:36"`
	DocumentID uint   `gorm:"primaryKey"`
}

type DocumentSection struct {
	ID         uint   `gorm:"primaryKey"`
	DocumentID uint   `gorm:"not null;index:idx_document_section,unique,priority:1"`
	Position   int    `gorm:"not null;index:idx_document_section,unique,priority:2"`
	Heading    string `gorm:"type:text;not null"`
	StartLine  int    `gorm:"not null"`
	EndLine    int    `gorm:"not null"`
	Text       string `gorm:"type:text;not null"`
}

type DocumentCitation = chat.Citation
