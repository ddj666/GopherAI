package model

import "GopherAI/internal/domain/document"

type PreparedTurn struct {
	Session    Session
	NewSession bool
	Documents  document.TurnDocuments
}

type TurnResultSnapshot struct {
	Turn     ChatTurn
	Question Message
	Session  Session
	Reply    *Message
}
