package model

import "time"

// MemorySnapshotCleanupJob 是用户删除记忆后清理历史快照的后台任务。
// 同一个会话的同一个逻辑事项最多保留一个任务；任务只记录编号和执行进度，不保存记忆正文。
type MemorySnapshotCleanupJob struct {
	ID            uint       `gorm:"primaryKey"`
	UserName      string     `gorm:"size:50;not null;index:idx_memory_cleanup_owner,priority:1"`
	SessionID     string     `gorm:"size:36;not null;uniqueIndex:uk_memory_snapshot_cleanup,priority:1"`
	MemoryGroupID string     `gorm:"size:36;not null;uniqueIndex:uk_memory_snapshot_cleanup,priority:2"`
	Cursor        uint       `gorm:"not null;default:0"`
	Status        string     `gorm:"size:16;not null;index:idx_memory_cleanup_schedule,priority:1"`
	Attempts      int        `gorm:"not null;default:0"`
	NextAttemptAt time.Time  `gorm:"not null;index:idx_memory_cleanup_schedule,priority:2"`
	LeaseUntil    *time.Time `gorm:"index:idx_memory_cleanup_lease"`
	LeaseToken    string     `gorm:"size:36;not null;default:''"`
	LastError     string     `gorm:"size:256;not null;default:''"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
