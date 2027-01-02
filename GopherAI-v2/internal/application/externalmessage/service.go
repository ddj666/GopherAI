package externalmessage

import (
	"GopherAI/internal/domain/external"
	"GopherAI/internal/domain/identity"

	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type Store interface {
	SaveExternal(context.Context, external.Message, func(string, string) error) (bool, error)
}
type Service struct {
	store Store
	image func(string, string) error
}

func New(store Store, image func(string, string) error) *Service { return &Service{store, image} }
func (s *Service) Consume(ctx context.Context, id string, body []byte) (external.Result, error) {
	var m external.Message
	var out external.Result
	if !utf8.Valid(body) || json.Unmarshal(body, &m) != nil || !identity.IsUUID(m.SessionID) || strings.TrimSpace(m.UserName) == "" || utf8.RuneCountInString(m.UserName) > 50 ||
		(strings.TrimSpace(m.Content) == "" && m.ImageID == "") || len(m.Content) > 16777215 ||
		(m.ImageID != "" && (!identity.IsUUID(m.ImageID) || s.image == nil)) ||
		(id != "" && m.EventID != "" && id != m.EventID) {
		return out, external.ErrInvalid
	}
	if m.EventID == "" {
		m.EventID = id
	}
	if len(m.EventID) > 128 || strings.TrimSpace(m.EventID) != m.EventID || !utf8.ValidString(m.EventID) {
		return out, external.ErrInvalid
	}
	out.Legacy = m.EventID == ""
	duplicate, err := s.store.SaveExternal(ctx, m, s.image)
	out.Duplicate = duplicate
	return out, err
}
