package document

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"encoding/json"
	"strings"
	"testing"
)

func TestHeadingParallel(t *testing.T) {
	for _, owner := range []int64{1, 2} {
		ids := []uint{1, 2}
		registry := citation.New(ids)
		d := NewSearch(nil, registry.Add, owner, true, ids)
		expected := map[uint]string{1: "杭州场", 2: "上海场"}
		if owner == 2 {
			expected[1], expected[2] = expected[2], expected[1]
		}
		for id, h := range expected {
			sections := rag.Split("## "+h+"\n### 报名信息\n报名费65元。", true)
			sections[1].ID = 3
			d.snapshots[id] = rag.Snapshot{Document: model.Document{ID: id, FileName: "通知.md", UserID: owner}, Sections: sections}
		}
		out := make(chan tool.Result, 2)
		for _, id := range ids {
			go func() { out <- d.candidates(t.Context(), Query{IDs: []uint{id}, SectionID: 3}) }()
		}
		results := []tool.Result{<-out, <-out}
		for _, r := range results {
			r.Merge.Apply(&r)
			if len(r.Documents) != 1 {
				t.Fatal(r.Status)
			}
			ref := r.Documents[0]
			if ref.Headings.Path[1] != expected[ref.DocumentID] || *registry.Resolve(ref.ID) != ref {
				t.Fatal(ref)
			}
			raw, err := json.Marshal(ref)
			var c chat.Citation
			if err != nil || strings.Contains(string(raw), "场") || json.Unmarshal(raw, &c) != nil || c.Headings.Current() != "" {
				t.Fatal(string(raw))
			}
			again := d.Execute(t.Context(), Query{IDs: []uint{ref.DocumentID}, Text: "报名费"})
			if len(again.Documents) != 1 || again.Documents[0] != ref {
				t.Fatal(again.Documents)
			}
		}
	}
}
