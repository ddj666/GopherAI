package model

import "time"

// ExternalMessageReceipt is committed in the same transaction as the external message.
type ExternalMessageReceipt struct {
	ID            uint64 `gorm:"primaryKey"`
	Source        string `gorm:"size:64;not null;uniqueIndex:uk_external_event,priority:1"`
	UserName      string `gorm:"size:64;not null;uniqueIndex:uk_external_event,priority:2"`
	EventID       string `gorm:"type:varbinary(128);not null;uniqueIndex:uk_external_event,priority:3"`
	SessionID     string `gorm:"size:36;not null"`
	MessageID     uint   `gorm:"not null"`
	PayloadDigest string `gorm:"size:64;not null"`
	CreatedAt     time.Time
}
