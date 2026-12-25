package rag

import (
	"GopherAI/internal/domain/retrieval"
	"context"
	"errors"
	"reflect"
	"testing"
)

type fixture struct {
	rev      retrieval.Revision
	hit      retrieval.Candidate
	fail, db bool
	calls    int
}

func (f *fixture) Ready(_ context.Context, _ int64, _ []uint) ([]retrieval.Revision, error) {
	if f.db {
		return nil, errors.New("db")
	}
	return []retrieval.Revision{f.rev}, nil
}
func (f *fixture) EmbedQuery(context.Context, string) ([]float32, error) {
	f.calls++
	if f.fail {
		return nil, errors.New("offline")
	}
	return []float32{1}, nil
}
func (f *fixture) Search(_ context.Context, owner int64, r []retrieval.Revision, _ []float32, k uint64) ([]retrieval.Candidate, error) {
	if owner != 9 || len(r) != 1 || r[0] != f.rev || k != 20 {
		return nil, errors.New("scope")
	}
	return []retrieval.Candidate{f.hit}, nil
}
func TestHybrid(t *testing.T) {
	docs := lexicalDocs(2, 4)
	f := &fixture{rev: retrieval.Revision{DocumentID: 1, Generation: 3}}
	s := docs[0].Sections[3]
	f.hit = retrieval.Candidate{Revision: f.rev, VectorRank: 1, Section: retrieval.Section{ID: s.ID, Position: s.Position, ContentHash: retrieval.Hash(retrieval.Input(docs[0].Document.FileName, s.Heading, s.Text))}}
	r := Retriever{Index: f, Model: f, Vectors: f, Limits: retrieval.LexicalLimits{PerFile: 8, TopK: 20}}
	ctx := context.Background()
	x, e := r.Retrieve(ctx, 9, docs, "假期", Coverage)
	if e != nil || len(x.Matches) != 1 || x.Matches[0].ID != s.ID || f.calls != 1 {
		t.Fatal(x, e)
	}
	x, e = r.Retrieve(ctx, 9, docs, "窗口", Coverage)
	if e != nil || len(x.Matches) != 5 || x.Matches[0].ID != s.ID || x.Matches[1].DocumentID != 2 {
		t.Fatal(x, e)
	}
	f.hit.Generation++
	for i := 0; i < 3; i++ {
		x, e = r.Retrieve(ctx, 9, docs, "窗口", Coverage)
		if e != nil || !reflect.DeepEqual(x.Matches, Search(docs, "窗口", Coverage)) {
			t.Fatal(i, x, e)
		}
		f.hit.Generation = f.rev.Generation
		f.hit.ContentHash = "invalid"
		f.fail = i == 1
	}
	r.Strict = true
	if _, e = r.Retrieve(ctx, 9, docs[:1], "窗口", Coverage); e == nil {
		t.Fatal("silent fallback")
	}
	r.Strict = false
	f.db = true
	if _, e = r.Retrieve(ctx, 9, docs, "窗口", Coverage); e == nil {
		t.Fatal("database error ignored")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = r.Retrieve(canceled, 9, docs, "窗口", Coverage); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestFuse(t *testing.T) {
	a := retrieval.Candidate{LexicalRank: 1, LexicalScore: 7}
	b := retrieval.Candidate{VectorRank: 1, VectorScore: .9}
	b.Position = 1
	got := fuse([]retrieval.Candidate{a, a}, []retrieval.Candidate{b, b})
	if len(got) != 2 || got[0] != (retrieval.Candidate{LexicalRank: 1, LexicalScore: 7, RRFScore: 1.0 / 61}) {
		t.Fatal(got)
	}
	b.Position = 0
	got = fuse([]retrieval.Candidate{a, a}, []retrieval.Candidate{b, b})
	if len(got) != 1 || got[0].RRFScore != 2.0/61 || got[0].LexicalScore != 7 || got[0].VectorScore != .9 {
		t.Fatal(got)
	}
}

func TestCompareHybridSources(t *testing.T) {
	docs := lexicalDocs(2, 1)
	s := docs[0].Sections[0]
	docs[1].Sections[0].Text = s.Text
	f := &fixture{rev: retrieval.Revision{DocumentID: 1, Generation: 3}}
	f.hit = retrieval.Candidate{Revision: f.rev, VectorRank: 1, Section: retrieval.Section{
		ID: s.ID, Position: s.Position, ContentHash: retrieval.Hash(retrieval.Input(docs[0].Document.FileName, s.Heading, s.Text)),
	}}
	r := Retriever{Index: f, Model: f, Vectors: f, Limits: retrieval.LexicalLimits{PerFile: 8, TopK: 20}}
	for _, tc := range []struct {
		strategy Strategy
		want     int
	}{{Coverage, 1}, {Coverage.ForComparison(), 2}, {Relevance, 1}, {Relevance.ForComparison(), 2}} {
		x, err := r.Retrieve(t.Context(), 9, docs, "窗口", tc.strategy)
		if err != nil || len(x.Matches) != tc.want || x.Timing.Degraded {
			t.Fatalf("%s: got %d sources, want %d, err %v", tc.strategy, len(x.Matches), tc.want, err)
		}
	}
}
