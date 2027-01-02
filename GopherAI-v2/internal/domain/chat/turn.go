package chat

import (
	"GopherAI/internal/domain/markdown"
	memorypolicy "GopherAI/internal/domain/memory"
)

type TurnStatus string

const (
	Processing TurnStatus = "processing"
	Completed  TurnStatus = "completed"
	Failed     TurnStatus = "failed"
	Stopped    TurnStatus = "stopped"
)

// 记忆快照在问答记录上的版本：-1 表示问答已创建但快照尚未建立，0 为没有快照的历史数据，
// 1 为按记忆编号恢复的旧格式，2 为带逻辑编号的当前格式。
const (
	MemorySnapshotPending = memorypolicy.SnapshotPending
	MemorySnapshotLegacy  = memorypolicy.SnapshotLegacy
	MemorySnapshotGroups  = memorypolicy.SnapshotGroups
)

type Citation struct {
	Headings   markdown.Context `json:"-" gorm:"-"`
	SectionID  uint             `json:"sectionId,omitempty"`
	DocumentID uint             `json:"documentId,string,omitempty"`
	ID         string           `json:"id"`
	FileName   string           `json:"fileName"`
	Heading    string           `json:"heading,omitempty"`
	StartLine  int              `json:"startLine"`
	EndLine    int              `json:"endLine"`
	Excerpt    string           `json:"excerpt"`
}

type ToolStep struct {
	Outcome   string `json:"outcome,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
	SourceRef string `json:"sourceRef,omitempty"`
	StepID    string `json:"stepId,omitempty"`
	Name      string `json:"name"`
	Input     string `json:"input"`
	Output    string `json:"output"`
	Status    string `json:"status"`
}

type ActiveStep struct {
	StepID  string `json:"stepId"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	Message string `json:"message"`
}
type Progress struct {
	Phase       string        `json:"phase,omitempty"`
	ActiveSteps *[]ActiveStep `json:"activeSteps,omitempty"`
	Revision    uint64        `json:"revision,omitempty"`

	Plan        *Plan  `json:"taskPlan,omitempty"`
	ExecutionID string `json:"executionId,omitempty"`
	RequestID   string `json:"requestId"`
	StepID      string `json:"stepId"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}
