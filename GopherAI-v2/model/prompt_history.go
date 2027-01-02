package model

type PromptHistory struct {
	Message
	TurnID             uint   `gorm:"column:turn_id"`
	ContextDocumentIDs []uint `gorm:"serializer:json"`
	TrackedDocuments   bool
}
