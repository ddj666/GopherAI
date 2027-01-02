package chat

import "GopherAI/internal/domain/document"

type PrepareTurnInput struct {
	ExpectedExecutionID         *string
	ExpectedScopeVersion        *uint64
	ExpectedSelectedDocumentIDs []string
	WorkerID                    string
	ExecutionID                 string
	RequestID                   string
	SessionID                   string
	Title                       string
	Question                    string
	ImageID                     string
	Retry                       bool
	DocumentScope               *document.DocumentScopeRequest
}
