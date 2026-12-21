package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"testing"
)

func observeDocs(a, b string, refs ...chat.Citation) *planning {
	plan := &chat.Plan{Tasks: []chat.Task{{ID: "A", Tool: "search_document", Status: "running", RequiredFacts: []string{a}}, {ID: "B", Tool: "search_document", Status: "running", RequiredFacts: []string{b}}, {ID: "C", Tool: "get_weather", DependsOn: []string{"B"}, InputFrom: map[string]string{"city": "B.city"}}}}
	p := &planning{documents: []uint{105, 208}, current: plan, evidence: map[string]map[string]factEvidence{}, observed: map[string]string{}}
	p.observe(executor.Item{Request: executor.Request{Name: "search_document", Tasks: []string{"A", "B"}}, Result: tool.Result{Status: "ok", Documents: refs}})
	task.Refresh(plan)
	return p
}

var hz = chat.Citation{ID: "D2", DocumentID: 105, FileName: "杭州活动", Excerpt: "举办城市：杭州。上海出发班车。报名年龄：18周岁"}
var sh = chat.Citation{ID: "D1", DocumentID: 208, FileName: "上海活动", Excerpt: "举办城市：上海"}

func TestV221P02(t *testing.T) {
	p := observeDocs("杭州|城市", "上海|城市", hz)
	p.current.Finish("completed")
	if p.current.Status != "partial" || p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status != "blocked" || p.current.Tasks[2].Status != "blocked" {
		t.Fatal(p.current)
	}
}
func TestV221P03(t *testing.T) {
	p := observeDocs("杭州|城市", "上海|城市", sh, hz)
	if p.current.Tasks[0].SourceIDs[0] != "D2" || p.current.Tasks[1].SourceIDs[0] != "D1" || p.current.Tasks[2].Status != "ready" {
		t.Fatal(p.current)
	}
}
func TestV221P04(t *testing.T) {
	p := observeDocs("#1|城市", "#2|城市", sh, hz)
	if p.current.Tasks[0].SourceIDs[0] != "D2" || p.current.Tasks[1].SourceIDs[0] != "D1" || planner.ValidateFactScopes(p.current.Tasks, 1) == nil {
		t.Fatal(p.current)
	}
}
func TestV221P05(t *testing.T) {
	p := observeDocs("城市", "年龄", hz)
	if p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status != "completed" {
		t.Fatal(p.current)
	}
}
func TestV221P06(t *testing.T) {
	other := sh
	other.DocumentID = 999
	p := observeDocs("#2|城市", "#1|城市", hz, other)
	if p.current.Tasks[0].Status == "completed" {
		t.Fatal("outside scope")
	}
	for _, raw := range []string{`{"city":"上海","sourceRef":"D2"}`, `{"city":"杭州","sourceRef":"D1"}`} {
		r := executor.Request{Name: "get_weather", Arguments: raw}
		p.prepare(&r)
		if r.Reject == "" {
			t.Fatal(raw)
		}
	}
	next := p.current.Copy()
	next.Tasks[1].Status = "pending"
	task.Transfer(next, p.current)
	if next.Tasks[1].Status != "completed" {
		t.Fatal("lost evidence")
	}
	p.current = next
	r := executor.Request{Name: "get_weather", Arguments: `{"city":"杭州","sourceRef":"D2"}`}
	p.prepare(&r)
	if r.Reject != "" {
		t.Fatal(r.Reject)
	}
}

func TestComparisonScope(t *testing.T) {
	p := observeDocs("开场时间", "报名费用", hz, sh)
	p.question = "比较两个活动的时间和费用"
	if !p.comparison() || planner.ValidateComparison(p.current.Tasks) == nil {
		t.Fatal("missing subjects")
	}
	p.question = "汇总报名费用和开场时间"
	if p.comparison() {
		t.Fatal("different fields must remain valid")
	}
}

func TestRejectUnregisteredDocumentEvidence(t *testing.T) {
	p := observeDocs("杭州|城市", "上海|城市")
	p.resolve = func(id string) *chat.Citation {
		if id == hz.ID {
			return &hz
		}
		return nil
	}
	forged := hz
	forged.Excerpt = "举办城市：上海"
	p.current.Tasks[0].Status = "running"
	p.current.Tasks[1].Status = "running"
	if p.observe(executor.Item{Request: executor.Request{Name: "search_document", Tasks: []string{"A", "B"}}, Result: tool.Result{Status: "ok", Documents: []chat.Citation{forged, sh}}}) {
		t.Fatal("unregistered excerpt")
	}
}

func (p *planning) observe(item executor.Item) bool { return p.observeBatch([]executor.Item{item}) }
