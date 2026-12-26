package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"testing"
	"time"
)

type remote232 struct{ fakeTurnStore }

func (*remote232) MaintainTurn(context.Context, chat.Lease, bool) (bool, error) { return true, nil }
func TestV232RemoteSignal(t *testing.T) {
	s := Service{store: &remote232{}}
	m := NewGenerationManager()
	g, _ := m.Register(t.Context(), Execution{})
	defer m.Release(g)
	if e := g.Append("partial"); e != nil {
		t.Fatal(e)
	}
	defer s.watchLease(g, model.ChatTurn{})()
	select {
	case <-g.Context().Done():
	case <-time.After(5 * time.Second):
		t.Fatal("remote stop")
	}
	out, e := g.Finish(Outcome{Status: chat.Completed}, func(Outcome) error { return nil })
	if e != nil || out.Status != chat.Stopped || out.Content != "partial" {
		t.Fatal(out, e)
	}
}
