package document

import (
	"GopherAI/model"
	"context"
	"testing"
)

type countingRepository struct {
	Repository
	reads [][]uint
	short int
}

func (f *countingRepository) Pinned(_ context.Context, owner int64, ids []uint) ([]model.Document, error) {
	f.reads = append(f.reads, ids)
	var docs []model.Document
	for _, id := range ids {
		docs = append(docs, model.Document{ID: id, UserID: owner})
	}
	return docs, nil
}
func (f *countingRepository) ShortContent(context.Context, int64, uint, int) (string, error) {
	f.short++
	return "short", nil
}
func TestTurnReaderReusesOnlyPinnedDocuments(t *testing.T) {
	f := new(countingRepository)
	s := NewService(f)
	r := s.ForTurn()
	ctx := t.Context()
	if _, err := r.PinnedMetadata(ctx, 1, []uint{1}); err != nil {
		t.Fatal(err)
	}
	docs, err := r.PinnedMetadata(ctx, 1, []uint{1, 2})
	if err != nil || len(docs) != 2 || len(f.reads) != 2 || len(f.reads[1]) != 1 || f.reads[1][0] != 2 {
		t.Fatalf("reads=%v err=%v", f.reads, err)
	}
	for _, reader := range []*TurnReader{r, r, s.ForTurn()} {
		if _, err := reader.LoadShortContent(ctx, 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := reader.PinnedMetadata(ctx, 1, []uint{1}); err != nil {
			t.Fatal(err)
		}
	}
	other, err := r.PinnedMetadata(ctx, 2, []uint{1})
	if err != nil || len(other) != 1 || other[0].UserID != 2 || len(f.reads) != 4 || f.short != 2 {
		t.Fatalf("reads=%v short=%d err=%v", f.reads, f.short, err)
	}
}
