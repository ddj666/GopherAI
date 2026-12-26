package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/storage"
	"GopherAI/model"
	"context"
	"testing"
)

type finalStore232 struct {
	fakeTurnStore
	turn   model.ChatTurn
	writes int
	mode   string
}

func (s *finalStore232) SaveReply(_ context.Context, _, _ string, _ chat.TurnStatus, t *model.ChatTurn, _ *model.Session) error {
	s.writes++
	if s.mode == "down" || s.writes == 1 && s.mode == "retry" {
		return storage.ErrTemporary
	}
	id := uint(2)
	t.ReplyID = &id
	t.Status = chat.Completed
	s.turn = *t
	if s.mode == "lost" {
		return storage.ErrTemporary
	}
	return nil
}
func (s *finalStore232) ReadTurn(context.Context, string, string) (model.ChatTurn, error) {
	if s.mode == "down" {
		return model.ChatTurn{}, storage.ErrTemporary
	}
	return s.turn, nil
}
func (s *finalStore232) ReadTurnMessage(context.Context, uint) (model.Message, error) {
	return model.Message{Content: "original"}, nil
}
func TestV232Persist(t *testing.T) {
	for _, mode := range []string{"retry", "lost", "down"} {
		t.Run(mode, func(t *testing.T) {
			turn := model.ChatTurn{Status: chat.Processing, ExecutionID: "e", LeaseToken: "t", UserName: "u", RequestID: "00000000-0000-4000-8000-000000000001"}
			f := &finalStore232{turn: turn, mode: mode}
			s := &Service{store: f}
			result := AutoResult{Content: "original"}
			g, _ := NewGenerationManager().Register(t.Context(), Execution{})
			ok := s.finalizeTurn(t.Context(), g, &turn, &model.Session{}, &result, nil, false)
			if mode == "down" {
				if ok || f.writes != 1 {
					t.Fatal(ok, f.writes)
				}
				return
			}
			if !ok || result.Status != chat.Completed || result.Content != "original" || result.ReplyID == nil || f.writes != map[string]int{"retry": 2, "lost": 1}[mode] {
				t.Fatalf("%v %+v %d", ok, result, f.writes)
			}
		})
	}
}
