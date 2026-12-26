package externalmessage

import (
	"GopherAI/internal/domain/external"
	"context"
	"testing"
)

type sink struct{ id string }

func (s *sink) SaveExternal(_ context.Context, m external.Message, _ func(string, string) error) (bool, error) {
	s.id = m.EventID
	return false, nil
}
func TestV232EventIDs(t *testing.T) {
	body := []byte(`{"session_id":"00000000-0000-4000-8000-000000000001","user_name":"u","is_user":true,"content":"双份"}`)
	db := &sink{}
	s := New(db, nil)
	r, e := s.Consume(t.Context(), "", body)
	if e != nil || !r.Legacy {
		t.Fatal(r, e)
	}
	r, e = s.Consume(t.Context(), "msg-1", body)
	if e != nil || r.Legacy || db.id != "msg-1" {
		t.Fatal(r, e)
	}
	for _, bad := range [][]byte{[]byte("{"), append(body[:len(body)-1], []byte(`,"event_id":"different"}`)...)} {
		if _, e = s.Consume(t.Context(), "msg-1", bad); e != external.ErrInvalid {
			t.Fatal(e)
		}
	}
}
