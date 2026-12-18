package rag

import (
	"fmt"
	"testing"

	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
)

func lexicalDocs(count, sections int) []Snapshot {
	var docs []Snapshot
	for id := 1; id <= count; id++ {
		s := Snapshot{Document: model.Document{ID: uint(id), FileName: fmt.Sprintf("%d.md", id)}}
		for i := 0; i < sections; i++ {
			s.Sections = append(s.Sections, model.DocumentSection{
				ID: uint(100*id + i), DocumentID: uint(id), Position: i,
				Text: fmt.Sprintf("窗口 %d-%d", id, i), StartLine: 2*i + 1, EndLine: 2*i + 1,
			})
		}
		docs = append(docs, s)
	}
	return docs
}

func TestLexicalLimitsAndEvidence(t *testing.T) {
	docs := lexicalDocs(3, 10)
	pool := RecallLexical(docs, "窗口", retrieval.LexicalLimits{PerFile: 8, TopK: 20})
	if len(pool) != 20 {
		t.Fatal(len(pool))
	}
	for i, h := range pool {
		if h.LexicalRank != i+1 || h.LexicalScore <= 0 || h.VectorRank != 0 || h.DocumentID != uint(i/8+1) || h.Position != i%8 {
			t.Fatalf("candidate %d: %+v", i, h)
		}
	}
	hits := SelectEvidence(docs, pool, Coverage)
	if len(hits) != 5 || hits[0].ID != 100 || hits[1].ID != 200 || hits[2].ID != 300 || hits[3].ID != 101 {
		t.Fatal(hits)
	}
	if pure := Search(docs[:1], "窗口", Relevance); len(pure) != 3 {
		t.Fatal(pure)
	}
	small := RecallLexical(docs, "窗口", retrieval.LexicalLimits{PerFile: 2, TopK: 3})
	if len(small) != 3 || small[2].ID != 200 {
		t.Fatal(small)
	}
	// A high score in the last file must displace a lower-scored earlier hit.
	docs[2].Sections[9].Heading = "窗口"
	top := RecallLexical(docs, "窗口", retrieval.LexicalLimits{PerFile: 1, TopK: 1})
	if len(top) != 1 || top[0].ID != 309 {
		t.Fatal(top)
	}
}

func TestPureCoverageKeepsLateUniqueDocument(t *testing.T) {
	docs := lexicalDocs(8, 3)
	for i := 1; i < 7; i++ {
		for j := range docs[i].Sections {
			docs[i].Sections[j].Text = docs[0].Sections[j].Text
		}
	}
	hits := Search(docs, "窗口", Coverage)
	// The first seven files share three distinct passages. Coverage takes
	// one from each of the first three files, then fills from the eighth.
	if len(hits) != 5 || hits[0].ID != 100 || hits[1].ID != 201 || hits[2].ID != 302 || hits[3].ID != 800 || hits[4].ID != 801 {
		t.Fatalf("late file lost: %+v", hits)
	}
}

func TestEvidenceRequiresTrustedSection(t *testing.T) {
	docs := lexicalDocs(1, 2)
	pool := RecallLexical(docs, "窗口", retrieval.LexicalLimits{PerFile: 2})
	pool[0], pool[1] = pool[1], pool[0]
	hits := SelectEvidence(docs, pool, Relevance)
	if len(hits) != 2 || hits[0].StartLine != 3 || hits[0].Text != "窗口 1-1" || hits[0].FileName != "1.md" {
		t.Fatal(hits)
	}
	outOfScope, wrongID, wrongPos, stale := pool[0], pool[0], pool[0], pool[0]
	outOfScope.DocumentID = 2
	wrongID.ID++
	wrongPos.Position = 0
	stale.VectorRank = 1
	stale.ContentHash = retrieval.Hash("changed")
	if got := SelectEvidence(docs, []retrieval.Candidate{outOfScope, wrongID, wrongPos, stale}, Coverage); len(got) != 0 {
		t.Fatal(got)
	}
	stale.ContentHash = retrieval.Hash(retrieval.Input("1.md", "", "窗口 1-1"))
	if got := SelectEvidence(docs, []retrieval.Candidate{stale}, Relevance); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestNeighborsPreserveOriginalEvidence(t *testing.T) {
	docs := lexicalDocs(2, 4)
	d := docs[0]
	for _, tc := range []struct {
		section      uint
		start, count int
	}{
		{100, 0, 2}, {102, 1, 3}, {103, 2, 2}, {docs[1].Sections[0].ID, 0, 0},
	} {
		got := Neighbors(d, tc.section, 1)
		if len(got) != tc.count {
			t.Fatalf("section %d: %d results", tc.section, len(got))
		}
		for i, m := range got {
			want := d.Sections[tc.start+i]
			if m.DocumentID != d.Document.ID || m.FileName != d.Document.FileName || m.ID != want.ID || m.Text != want.Text || m.StartLine != want.StartLine || m.EndLine != want.EndLine {
				t.Fatalf("unexpected neighbor %+v", m)
			}
		}
	}
}
