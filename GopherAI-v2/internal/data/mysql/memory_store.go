package mysql

import "gorm.io/gorm"

// MemoryStore 是会话结构化记忆的数据入口。
type MemoryStore struct{ db *gorm.DB }

func NewMemoryStore(db *gorm.DB) *MemoryStore { return &MemoryStore{db: db} }
