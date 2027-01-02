package model

import (
	"time"

	"gorm.io/gorm"
)

type Session struct {
	DocumentScopeVersion uint64         `gorm:"not null;default:0" json:"-"`
	MemoryRevision       uint64         `gorm:"not null;default:0" json:"-"`
	SummaryRevision      uint64         `gorm:"not null;default:0" json:"-"`
	HistoryVersion       uint64         `gorm:"not null;default:0" json:"-"`
	DocumentMode         string         `gorm:"size:8;not null;default:all" json:"-"`
	ID                   string         `gorm:"primaryKey;type:varchar(36);index:idx_session_activity,priority:3;index:idx_session_creation,priority:3" json:"id"`
	UserName             string         `gorm:"index:idx_session_activity,priority:1;index:idx_session_creation,priority:1;not null" json:"username"`
	Title                string         `gorm:"type:varchar(100)" json:"title"`
	TitleManuallySet     bool           `gorm:"not null;default:false" json:"-"`
	CreatedAt            time.Time      `gorm:"index:idx_session_creation,priority:2" json:"created_at"`
	UpdatedAt            time.Time      `gorm:"index:idx_session_activity,priority:2" json:"updated_at"`
	DeletedAt            gorm.DeletedAt `gorm:"index" json:"-"`
}

type SessionInfo struct {
	SessionID string    `json:"sessionId"`
	Title     string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Number    int       `json:"number,omitempty"`
}
