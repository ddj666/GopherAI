package model

import "time"

type SessionMemory struct {
	DeletedDigest string `gorm:"size:64" json:"-"`
	ID            uint   `json:"id"`
	UserName      string `gorm:"size:50;not null" json:"-"`
	SessionID     string `gorm:"size:36;not null;index:idx_session_memory_key,priority:1;index:idx_session_memory_status,priority:1;index:idx_session_memory_group,priority:1" json:"-"`
	// MemoryGroupID 是同一次事项创建的逻辑编号，用于区分同名但独立创建的事项。
	MemoryGroupID   string    `gorm:"size:36;not null;default:'';index:idx_session_memory_group,priority:2" json:"-"`
	MemoryKey       string    `gorm:"size:64;not null;index:idx_session_memory_key,priority:2" json:"key"`
	Kind            string    `gorm:"size:12;not null" json:"kind"`
	Content         string    `gorm:"size:320;not null" json:"content"`
	SourceMessageID uint      `json:"sourceMessageId,omitempty"`
	Status          string    `gorm:"size:12;not null;index:idx_session_memory_status,priority:2;index:idx_session_memory_group,priority:3" json:"-"`
	AppliedThrough  uint      `gorm:"not null;default:0" json:"-"`
	DocumentIDs     []uint    `gorm:"type:text;serializer:json" json:"-"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}
