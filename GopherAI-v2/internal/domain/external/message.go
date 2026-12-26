package external

import "errors"

var ErrInvalid = errors.New("invalid external message")
var ErrConflict = errors.New("external message id conflict")

type Message struct {
	EventID   string `json:"event_id,omitempty"`
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
	UserName  string `json:"user_name"`
	IsUser    bool   `json:"is_user"`
	ImageID   string `json:"image_id,omitempty"`
}
type Result struct{ Duplicate, Legacy bool }
