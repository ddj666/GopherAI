package model

import "time"

type DocumentVectorIndex struct {
	ID              uint
	DocumentID      uint   `gorm:"not null;uniqueIndex:ux_doc_vector_version"`
	IndexVersion    string `gorm:"size:64;not null;uniqueIndex:ux_doc_vector_version"`
	UserID          int64  `gorm:"not null;index:idx_vector_owner_status"`
	Status          string `gorm:"size:24;not null;index:idx_vector_owner_status;index:idx_vector_status_time"`
	ContentHash     string `gorm:"type:char(64);not null"`
	EmbeddingModel  string `gorm:"size:128;not null"`
	Dimension       int
	Generation      int64
	TotalSections   int
	IndexedSections int
	LastError       string `gorm:"size:512"`
	CreatedAt       time.Time
	UpdatedAt       time.Time `gorm:"index:idx_vector_status_time"`
}

type DocumentVectorJob struct {
	ID           uint
	UserID       int64
	DocumentID   uint   `gorm:"not null;uniqueIndex:ux_vector_job"`
	IndexVersion string `gorm:"size:64;not null;uniqueIndex:ux_vector_job"`
	Generation   int64  `gorm:"not null;uniqueIndex:ux_vector_job"`
	Action       string `gorm:"size:16;not null;uniqueIndex:ux_vector_job"`
	Status       string `gorm:"size:16;index:idx_vector_retry;index:idx_vector_lease"`
	Attempts     int
	NextRetryAt  time.Time  `gorm:"type:datetime(3);index:idx_vector_retry"`
	LeaseToken   string     `gorm:"size:36"`
	LeaseUntil   *time.Time `gorm:"type:datetime(3);index:idx_vector_lease"`
	LastError    string     `gorm:"size:512"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (DocumentVectorIndex) TableName() string { return "document_vector_indexes" }
