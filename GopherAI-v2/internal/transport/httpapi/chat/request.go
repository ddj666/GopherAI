package chat

import chatapp "GopherAI/internal/application/chat"

type sendRequest chatapp.AutoRequest

type stopRequest struct {
	ExecutionID string `json:"executionId"`
}
