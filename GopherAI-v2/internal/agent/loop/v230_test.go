package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV230DocumentFactConsistency(t *testing.T) {
	const q = "请先制定任务计划，分别核对活动举办城市、签到时间、最近地铁站，再查举办城市现在的天气。"
	if s := planner.SingleSession(q); s != "" {
		t.Errorf("unexpected subject %q", s)
	}
	for _, input := range []string{q, "核对活动举办城市、签到时间"} {
		p := observeDocs("活动举办城市", "活动签到时间")
		p.question = input
		p.observe(batchDoc("D1", "举办城市为杭州，会场为西湖厅。9 月 18 日 09:00 签到，09:30 开场。"))
		for _, field := range []string{"举办城市", "签到时间"} {
			if f, ok := p.facts.Find(field); !ok || f.Status != planner.Confirmed {
				t.Errorf("subject=%q field=%s status=%s", p.facts.Subject, field, f.Status)
			}
		}
	}
}

func TestV230ScheduleLookupGate(t *testing.T) {
	p := observeDocs("举办城市", "签到时间")
	p.question = "核对举办城市、签到时间"
	p.current.PlanVersion = 1
	p.current.Tasks[0].Status = "ready"
	p.current.Tasks[1].Status = "ready"
	if !p.scheduleLookupOnly() {
		t.Fatal("document lookup was optional")
	}
	p.current.Tasks[2].Status = "ready"
	if p.scheduleLookupOnly() {
		t.Fatal("independent weather hidden")
	}
	p.current.Tasks[2].Status = "blocked"
	p.current.PlanVersion = 2
	if p.scheduleLookupOnly() {
		t.Fatal("forced replan")
	}
}

func TestV230Bindings(t *testing.T) {
	a := batchDoc("D1", "举办城市为杭州。09:00 签到。")
	b := batchDoc("D2", "最近地铁站为凤起路站。")
	b.Result.Documents[0].DocumentID = 208
	t.Run("IC05-IC11-IC16", func(t *testing.T) {
		for _, items := range [][]executor.Item{{a, b}, {b, a}} {
			p := observeDocs("举办城市", "签到时间")
			p.current.Tasks = append(p.current.Tasks, chat.Task{ID: "D", Tool: "search_document", RequiredFacts: []string{"最近地铁站"}})
			merged := batchDoc("D1", "")
			merged.Result.Documents = []chat.Citation{items[0].Result.Documents[0], items[1].Result.Documents[0]}
			p.observe(merged)
			for i, f := range p.facts.Entries() {
				if f.Status != planner.Confirmed || f.Sources[0].ID != []string{"D1", "D1", "D2"}[i] || f.Value != []string{"杭州", "09:00", "凤起路站"}[i] {
					t.Fatal(f)
				}
				f.Sources[0].ID = "unsafe"
			}
			if p.facts.Entries()[0].Sources[0].ID != "D1" || p.current.Tasks[3].Status != "completed" {
				t.Fatal(p.current)
			}
		}
	})
	t.Run("IC12-IC13-IC14", func(t *testing.T) {
		p := observeDocs("举办城市", "签到时间")
		p.current.Tasks[0].RequiredFacts = []string{"举办城市", "最近地铁站"}
		p.observe(a)
		if p.current.Tasks[0].Status == "completed" {
			t.Fatal("partial requirements")
		}
		p.observe(b)
		if p.current.Tasks[0].Status != "completed" || len(p.current.Tasks[0].SourceIDs) != 2 {
			t.Fatal(p.current)
		}
	})
	t.Run("IC15-IC17", func(t *testing.T) {
		p := observeDocs("杭州|举办城市", "#2|签到时间", a.Result.Documents[0])
		if p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status == "completed" {
			t.Fatal(p.current)
		}
		p.current.Tasks[0].RequiredFacts = []string{"上海|举办城市"}
		p.refreshFacts()
		if p.current.Tasks[0].Status == "completed" || len(p.current.Tasks[0].SourceIDs) > 0 {
			t.Fatal(p.current)
		}
	})
}
