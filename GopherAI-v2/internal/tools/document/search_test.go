package document

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/data/rag"
	"GopherAI/model"
	"context"
	"strings"
	"testing"
)

func TestDocumentSearchRetryAndCitations(t *testing.T) {
	text := "活动地点在杭州。\n\n" + strings.Repeat("背景资料", 600)
	references := citation.New([]uint{1, 2})
	lookup := Search{
		ids:   []uint{1, 2},
		names: []tool.DocumentName{{ID: 1, FileName: "活动.md"}, {ID: 2, FileName: "交通.txt"}},
		snapshots: map[uint]rag.Snapshot{
			1: {Document: model.Document{ID: 1, FileName: "活动.md"}, Sections: rag.Split(text, true)},
			2: {Document: model.Document{ID: 2, FileName: "交通.txt"}, Sections: rag.Split("最近车站是西门站。", false)},
		},
		record: references.Add,
	}
	if result := lookup.Execute(t.Context(), Query{Text: "有机化学", Strategy: rag.Coverage}); result.Status != "no_match" || len(result.Files) != 2 {
		t.Fatalf("first search should miss: %+v", result)
	}
	result := lookup.Execute(t.Context(), Query{Text: "活动地点", IDs: []uint{1}, Strategy: rag.Relevance})
	if result.Status != "ok" || len(result.Documents) != 1 || result.Documents[0].ID != "D1" {
		t.Fatalf("retry did not recover the original evidence: %+v", result)
	}
	other := lookup.Execute(t.Context(), Query{Text: "最近车站", IDs: []uint{2}, Strategy: rag.Relevance})
	if other.Status != "ok" || len(other.Documents) != 1 || other.Documents[0].ID != "D2" {
		t.Fatalf("different files at the same section position must have distinct references: %+v", other)
	}
	denied := lookup.Execute(t.Context(), Query{Text: "活动地点", IDs: []uint{9}, Strategy: rag.Relevance})
	if denied.Status != "out_of_scope" || len(denied.Documents) != 0 {
		t.Fatalf("out-of-scope documents must never be searched: %+v", denied)
	}
	citations := references.Sources("活动在杭州。【D1】 [D99] [D1] [D2]")
	if len(citations) != 2 || citations[0].FileName != "活动.md" || citations[0].Excerpt != "活动地点在杭州。" || citations[1].DocumentID != 2 {
		t.Fatalf("saved citations must be verified, unique, and use original text: %+v", citations)
	}

	references.RecordWeather("杭州", "D1")
	citations = references.Sources("杭州当前气温 19 度。")
	if len(citations) != 1 || citations[0].DocumentID != 1 {
		t.Fatalf("weather evidence must use a retrieved passage matching the reported city: %+v", citations)
	}
}

type shortReader struct{ Reader }

func (shortReader) LoadShortContent(context.Context, int64, uint) (string, error) {
	return "第一行\r\n第二行", nil
}

func TestLexicalShortFallback(t *testing.T) {
	search := NewSearch(shortReader{}, citation.New([]uint{1}).Add, 1, true, []uint{1})
	search.snapshots[1] = rag.Snapshot{Document: model.Document{ID: 1, FileName: "短文.txt"}, Sections: rag.Split("第一行\n第二行", false)}
	result := search.Execute(t.Context(), Query{Text: "缺少依据", Strategy: rag.Relevance})
	if result.Status != "ok" || len(result.Documents) != 1 {
		t.Fatal(result)
	}
	ref := result.Documents[0]
	if ref.ID != "D1" || ref.StartLine != 1 || ref.EndLine != 2 || ref.Excerpt != "第一行\n第二行" {
		t.Fatal(ref)
	}
}

type rejectedReader struct{ Reader }

func (rejectedReader) Retrieve(context.Context, int64, []rag.Snapshot, string, rag.Strategy) (rag.Recall, error) {
	return rag.Recall{Filtered: true}, nil
}
func TestRejectedShortEvidence(t *testing.T) {
	search := NewSearch(rejectedReader{}, citation.New([]uint{1}).Add, 1, true, []uint{1})
	search.snapshots[1] = rag.Snapshot{Document: model.Document{ID: 1, FileName: "短文.txt"}}
	search.names = []tool.DocumentName{{ID: 1, FileName: "短文.txt"}}
	result := search.Execute(t.Context(), Query{Text: "型号", Strategy: rag.Relevance})
	if result.Status != "no_match" || len(result.Documents) != 0 {
		t.Fatal(result)
	}
}

func TestCompareIdenticalSources(t *testing.T) {
	for _, tc := range []struct {
		q    string
		want int
	}{
		{"请对比两份通知的签到时间", 2}, {"两份资料的签到时间是否一致？", 2}, {"请查签到时间", 1},
		{"两份通知的签到时间相同吗？", 2}, {"我比较关心签到时间", 1},
	} {
		refs := citation.New([]uint{1, 2})
		lookup := NewSearch(nil, refs.Add, 1, true, []uint{1, 2})
		for id := uint(1); id <= 2; id++ {
			lookup.snapshots[id] = rag.Snapshot{Document: model.Document{ID: id, FileName: "通知.md"}, Sections: rag.Split("签到时间为上午九点。\n\n签到时间为上午九点。", true)}
		}
		lookup.names = []tool.DocumentName{{ID: 1, FileName: "通知.md"}, {ID: 2, FileName: "通知.md"}}
		lookup.Entry(tc.q)
		query := Query{Text: "签到时间", Strategy: rag.Coverage}
		r := lookup.candidates(t.Context(), query)
		r.Merge.Apply(&r)
		if len(r.Documents) != tc.want {
			t.Errorf("%s: got %d sources, want %d", tc.q, len(r.Documents), tc.want)
		}
		if len(r.Documents) == 2 && (r.Documents[0].DocumentID == r.Documents[1].DocumentID || r.Documents[0].ID == r.Documents[1].ID) {
			t.Error("merged distinct source IDs")
		}
		query.Strategy = rag.Relevance
		if r := lookup.Execute(t.Context(), query); len(r.Documents) != tc.want {
			t.Errorf("%s relevance: got %d sources, want %d", tc.q, len(r.Documents), tc.want)
		}
		query.IDs = []uint{1}
		if s := lookup.Execute(t.Context(), query); len(s.Documents) != 1 || s.Documents[0].DocumentID != 1 {
			t.Error("wrong single source")
		}
		query.IDs = []uint{3}
		if s := lookup.Execute(t.Context(), query); s.Status != "out_of_scope" {
			t.Error("scope bypassed")
		}
	}
}
