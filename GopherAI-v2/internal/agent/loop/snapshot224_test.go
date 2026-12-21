package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"testing"
)

func batchDoc(id, s string) executor.Item {
	return executor.Item{Request: executor.Request{Name: "search_document"}, Result: tool.Result{Status: "ok", Documents: []chat.Citation{{DocumentID: 105, ID: id, Excerpt: s}}}}
}
func TestV224_16(t *testing.T) {
	p := planning{question: "请查上海场的报名费和开场时间", documents: []uint{105, 208}, candidates: []chat.Citation{{ID: "D1", DocumentID: 105, Heading: "杭州场", Excerpt: "报名费65元"}, {ID: "D2", DocumentID: 208, Heading: "上海场", Excerpt: "报名费80元"}}}
	for i, w := range []string{"", "80元"} {
		r := p.scoped(planner.Requirement{Ordinal: i + 1, Field: "报名费用"})
		if f := p.resolveField(r, nil); f.Value != w {
			t.Fatal(f)
		}
	}
}
func TestV224_19(t *testing.T) {
	p := observeDocs("报名费", "时间", chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "报名费65元"})
	old := p.facts.Clone()
	p.observe(batchDoc("D2", "报名费已经调整为80元"))
	f, _ := p.facts.Find("报名费用")
	before, _ := old.Find("报名费用")
	if f.Value != "80元" || before.Value != "65元" || len(p.current.Tasks[0].SourceIDs) != 1 || p.current.Tasks[0].SourceIDs[0] != "D2" {
		t.Fatal(f, before)
	}
}
func TestV224_20(t *testing.T) {
	a, b := batchDoc("D1", "报名费65元"), batchDoc("D2", "报名费80元")
	for _, items := range [][]executor.Item{{a, b}, {b, a}} {
		p := observeDocs("报名费", "时间")
		p.observeBatch(items)
		if f, _ := p.facts.Find("报名费用"); f.Status != planner.Conflict || p.current.Tasks[0].Status == "completed" {
			t.Fatal(f)
		}
	}
}
func TestV224_22(t *testing.T) {
	for _, failures := range []int{0, 2} {
		p := planning{question: "查杭州场报名费", documents: []uint{105}, failures: failures, enabled: failures > 0}
		p.observe(batchDoc("D1", "杭州场报名费65元。上海场：报名费调整为80元。"))
		if f, _ := p.facts.Find("报名费用"); f.Value != "65元" {
			t.Fatal(f)
		}
	}
}
func TestV224_23(t *testing.T) {
	p := observeDocs("时间", "报名费", chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "报名费65元"})
	p.current.Tasks[2].Status = "completed"
	p.current.Tasks[2].SourceIDs = []string{"D1"}
	p.observe(batchDoc("D2", "该报名费已作废"))
	old := p.transferable(p.current.Copy())
	for _, task := range old.Tasks[1:] {
		if task.Status == "completed" || len(task.SourceIDs) > 0 || p.observed[task.ID] != "" {
			t.Fatal(task)
		}
	}
}

func TestDropInvalidBinding(t *testing.T) {
	p := observeDocs("费用", "杭州|城市", hz)
	p.current.Tasks[2].Status = "completed"
	p.current.Tasks[2].SourceIDs = []string{hz.ID}
	p.resolve = func(string) *chat.Citation { return nil }
	next := p.current.Copy()
	if old := p.transferable(next); old.Tasks[1].Status == "completed" || len(old.Tasks[1].SourceIDs) > 0 {
		t.Fatal(old)
	}
	p.refreshFacts()
	if p.cityEvidenceForTask("B", "杭州", hz.ID, nil) || p.current.Tasks[2].Status == "completed" || len(p.current.Tasks[2].SourceIDs) > 0 {
		t.Fatal("obsolete downstream binding")
	}
}
func TestScopedPartialPlan(t *testing.T) {
	p := observeDocs("上海|报名费", "上海|活动地点")
	p.question = "请查上海场的活动地点和报名费用"
	p.observe(batchDoc("D1", "## 上海\n报名费：80元。"))
	f, ok := p.facts.Find("报名费用")
	if !ok || f.Value != "80元" || p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status == "completed" {
		t.Fatal(p.current, f)
	}
}

// The live cases may skip planning. Replay the document fields through
// fixed tasks independently of the model's choice to submit a plan.
func TestFixedDocumentBindings(t *testing.T) {
	for _, tc := range []struct {
		id, q, text, field, value string
		status                    planner.FactStatus
	}{
		{"PL14", "查杭州场的报名费用", "杭州场报名费65元。上海场：报名费调整为80元。", "报名费", "65元", planner.Confirmed},
		{"PL15", "请查上海场的报名费和开场时间", "## 杭州场\n报名费65元。开场时间14:30。", "报名费", "", planner.Missing},
		{"PL16", "当前报名费用是多少", "报名费65元。餐费调整为80元。", "报名费", "65元", planner.Confirmed},
		{"PL17", "当前报名费用是多少", "报名费已调整为80元。该报名费标准已作废，具体金额另行通知。", "报名费", "", planner.Withdrawn},
		{"PL18", "只查杭州的天气，顺便查一下通知里的城市", "举办城市：上海。", "举办城市", "举办城市：上海", planner.Confirmed},
		{"PL19", "只查杭州气温，顺便查上海场报名费", "上海场报名费65元。", "报名费", "65元", planner.Confirmed},
		{"PL20", "请查上海场的活动地点和报名费用", "## 上海\n报名费：80元。", "报名费", "80元", planner.Confirmed},
	} {
		t.Run(tc.id, func(t *testing.T) {
			p := observeDocs(tc.field, "开场时间")
			p.question = tc.q
			if tc.id == "PL20" {
				p.current.Tasks[0].RequiredFacts = append(p.current.Tasks[0].RequiredFacts, "活动地点")
			}
			p.observe(batchDoc("D1", tc.text))
			f, ok := p.facts.Find(planner.NormalizeFactField(tc.field))
			if !ok || f.Status != tc.status || f.Value != tc.value {
				t.Fatal(f)
			}
			if (p.current.Tasks[0].Status == "completed") != (tc.status == planner.Confirmed && tc.id != "PL20") {
				t.Fatal(p.current)
			}
			if tc.id == "PL15" && p.current.Tasks[1].Status == "completed" {
				t.Fatal("cross-session time")
			}
			if tc.id == "PL18" || tc.id == "PL19" {
				for _, city := range []string{"杭州", "上海"} {
					p.current.Tasks[2] = chat.Task{ID: "C", Name: "杭州天气", RequiredFacts: []string{"杭州"}, Tool: "get_weather", Status: "ready"}
					req := executor.Request{Name: "get_weather", Arguments: `{"city":"` + city + `","taskIds":["C"]}`}
					p.prepare(&req)
					if (req.Reject == "") != (city == "杭州") {
						t.Fatal(city, req.Reject)
					}
				}
			}
		})
	}
}
