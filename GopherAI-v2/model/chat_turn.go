package model

import (
	"GopherAI/internal/domain/chat"
	"time"
)

type ChatTurn struct {
	WorkerID           string             `gorm:"size:64" json:"-"`
	LeaseToken         string             `gorm:"size:36" json:"-"`
	LeaseUntil         *time.Time         `gorm:"type:datetime(3);index:idx_chat_turn_lease,priority:2;index:idx_chat_owner_live,priority:3" json:"-"`
	HeartbeatAt        *time.Time         `gorm:"type:datetime(3)" json:"-"`
	StopRequestedAt    *time.Time         `gorm:"type:datetime(3)" json:"-"`
	ErrorCode          string             `gorm:"size:64" json:"-"`
	TaskPlan           *chat.Plan         `gorm:"type:mediumtext;serializer:json"`
	ExecutionMetrics   *string            `gorm:"type:text"`
	ExecutionID        string             `gorm:"size:36;not null;default:''"`
	HistoryVersion     uint64             `gorm:"not null;default:0;index:idx_chat_turn_history,priority:2"`
	DocumentMode       string             `gorm:"size:8"`
	DocumentIDs        []uint             `gorm:"type:text;serializer:json"`
	ContextDocumentIDs []uint             `gorm:"type:text;serializer:json"`
	TrackedDocuments   bool               `gorm:"not null;default:false"`
	PromptTokens       int                `gorm:"not null;default:0"`
	UserName           string             `gorm:"primaryKey;size:64;index:idx_chat_owner_live,priority:1"`
	RequestID          string             `gorm:"primaryKey;size:36"`
	SessionID          string             `gorm:"size:36;not null;index:idx_chat_turn_session_status,priority:1;index:idx_chat_turn_history,priority:1;index:idx_chat_turn_snapshot,priority:1"`
	UserMessageID      uint               `gorm:"not null;uniqueIndex;index:idx_chat_turn_snapshot,priority:2"`
	ReplyID            *uint              `gorm:"uniqueIndex"`
	Status             chat.TurnStatus    `gorm:"size:16;not null;index:idx_chat_turn_session_status,priority:2;index:idx_chat_turn_lease,priority:1;index:idx_chat_owner_live,priority:2"`
	ErrorMessage       string             `gorm:"size:256;not null"`
	Sources            []string           `gorm:"type:text;serializer:json"`
	Citations          []DocumentCitation `gorm:"type:mediumtext;serializer:json"`
	Steps              []ToolStep         `gorm:"type:mediumtext;serializer:json"`
	// MemorySnapshot 保存本轮实际注入模型的结构化记忆，重新生成时按快照还原。
	MemorySnapshot        string `gorm:"type:mediumtext" json:"-"`
	MemorySnapshotVersion int    `gorm:"not null;default:0" json:"-"`
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

type ToolStep = chat.ToolStep

const (
	ChatProcessing = chat.Processing
	ChatCompleted  = chat.Completed
	ChatFailed     = chat.Failed
	ChatStopped    = chat.Stopped
)

func (t ChatTurn) VisiblePlan() *chat.Plan {
	if t.TaskPlan == nil || t.TaskPlan.SchemaVersion != 1 || t.ExecutionID == "" || t.TaskPlan.ExecutionID != t.ExecutionID {
		return nil
	}
	return t.TaskPlan
}
