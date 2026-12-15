package document

import (
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"testing"
)

func TestEmptyScopeAndExplicitReference(t *testing.T) {
	for _, q := range []string{"如何创建一份文件？", "那里天气怎么样？", "我保存的界面偏好是什么？", "文档数据库有什么特点？", "技术文档写作有哪些技巧？"} {
		search := NewSearch(nil, nil, 1, false, nil)
		if ExplicitReference(q) || search.Entry(q).Unavailable == "" {
			t.Fatalf("offered empty search for %s", q)
		}
	}
	for _, q := range []string{"两份文件写的活动日期不同，听哪个？", "文档有没有明确说明包餐？", "资料是否包含退款说明？"} {
		for _, selected := range []bool{false, true} {
			d := NewSearch(nil, nil, 1, selected, nil)
			entry := d.Entry(q)
			if !ExplicitReference(q) || entry.Unavailable != "" {
				t.Fatalf("missing explicit search for %s", q)
			}
			result := d.Execute(t.Context(), Query{Text: "说明"})
			want := "no_document"
			if selected {
				want = "empty_scope"
			}
			if result.Status != want || !entry.Exhausted() {
				t.Fatalf("unexpected result: %+v", result)
			}
		}
	}
}

func TestExhaustionRequiresEveryDocumentAndSection(t *testing.T) {
	d := NewSearch(nil, func(ref chat.Citation) chat.Citation { return ref }, 1, true, []uint{1, 2})
	d.snapshots[1] = rag.Snapshot{Document: model.Document{ID: 1}, Sections: []model.DocumentSection{{ID: 1, Position: 0}, {ID: 2, Position: 1}}}
	d.snapshots[2] = rag.Snapshot{Document: model.Document{ID: 2}, Sections: []model.DocumentSection{{ID: 3, Position: 0}}}
	entry := d.Entry("根据资料回答")
	for i, q := range []Query{{IDs: []uint{1}, SectionID: 1}, {IDs: []uint{1}, SectionID: 1}, {IDs: []uint{1}, SectionID: 2}, {IDs: []uint{2}, SectionID: 3}} {
		result := d.Execute(t.Context(), q)
		if result.Status != "ok" || entry.Exhausted() != (i == 3) {
			t.Fatalf("search %d: %+v", i, result)
		}
	}
}
