package chat

import (
	"context"
	"errors"
	"testing"

	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"github.com/google/uuid"
)

type progress233 struct {
	fakeTurnStore
	turn model.ChatTurn
}

func (f *progress233) ReadProgress(context.Context, string, string) (model.ChatTurn, error) {
	return f.turn, nil
}
func TestV233Progress(t *testing.T) {
	ctx := t.Context()
	key := Execution{Owner: "owner", RequestID: uuid.NewString(), ExecutionID: uuid.NewString()}
	store := &progress233{turn: model.ChatTurn{ExecutionID: key.ExecutionID, Status: model.ChatProcessing}}
	s := &Service{store: store, generations: NewGenerationManager()}
	read := func(since uint64) ProgressResult {
		v, e := s.GetProgress(ctx, key.Owner, key.RequestID, key.ExecutionID, since)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if !read(0).StatusOnly {
		t.Fatal("remote worker")
	}
	g, _ := s.generations.Register(ctx, key)
	defer s.generations.Release(g)
	g.Advance("search_document", "", "search")
	first := read(0)
	if !first.Changed || first.Progress == nil || read(first.Revision).Changed {
		t.Fatal("advance")
	}
	g.RecordStep(chat.ToolStep{Name: "search_document"})
	second := read(first.Revision)
	if second.Progress != nil || len(second.Steps) != 1 || !second.Changed {
		t.Fatal("step")
	}
	plan := &chat.Plan{ExecutionID: key.ExecutionID, Sequence: 1, Tasks: []chat.Task{{InputFrom: map[string]string{"city": "document"}}}}
	g.UpdatePlan(plan)
	plan.Tasks[0].InputFrom["city"] = "changed"
	if read(second.Revision).TaskPlan.Tasks[0].InputFrom["city"] != "document" {
		t.Fatal("shared input map")
	}
	if read(second.Revision).TaskPlan == nil {
		t.Fatal("plan")
	}
	if _, err := s.GetProgress(ctx, key.Owner, key.RequestID, uuid.NewString(), 0); !errors.Is(err, chat.ErrExecutionConflict) {
		t.Fatal("stale")
	}
	store.turn.Status = model.ChatCompleted
	if read(0).Status != chat.Completed {
		t.Fatal("terminal")
	}
}
