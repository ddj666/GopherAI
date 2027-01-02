package model

import "time"

// SessionSummary 保存会话里已经滑出原文窗口的历史摘要。
// UpToTurn 是摘要覆盖到的最后一个轮次键，与 historyTurnOrder 的取值一致。
type SessionSummary struct {
	SessionID   string `gorm:"primaryKey;type:varchar(36)"`
	UserName    string `gorm:"index;not null;type:varchar(50)"`
	UpToTurn    uint   `gorm:"not null"`
	Content     string `gorm:"type:mediumtext"`
	DocumentIDs []uint `gorm:"type:text;serializer:json"`
	// LastAttemptAt 记录最近一次失败时间，成功后清空退避。
	LastAttemptAt time.Time
	// AttemptRevision 记录退避所属的摘要版本；只有与当前版本一致时退避才生效，
	// 资料范围再次变化后可以按新范围重新判断。
	AttemptRevision uint64 `gorm:"not null;default:0" json:"-"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}
