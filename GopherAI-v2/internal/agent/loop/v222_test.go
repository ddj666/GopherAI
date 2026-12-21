package loop

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func venueFixture(file string) chat.Citation {
	return chat.Citation{ID: "D1", DocumentID: 105, FileName: file, Heading: "杭州场", Excerpt: "举办城市：杭州。活动地点：杭州国际会议中心。"}
}
func checkVenue(t *testing.T, file string) {
	p := observeDocs("杭州|活动地点", "上海|活动地点", venueFixture(file))
	p.current.Finish("completed")
	if p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status != "blocked" {
		t.Fatal(p.current.Tasks)
	}
}
func TestV222E01(t *testing.T) { checkVenue(t, "杭州与上海活动汇总.md") }
func TestV222E02(t *testing.T) { checkVenue(t, "杭州活动.md") }
func TestV222E13(t *testing.T) {
	p := observeDocs("报名费", "开场时间", chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "报名费：65 元。开场时间：14:30。"})
	if p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status != "completed" {
		t.Fatal(p.current.Tasks)
	}
}

func TestV222E03(t *testing.T) {
	a := venueFixture("杭州与上海活动汇总.md")
	b := a
	b.Heading = "上海场"
	b.ID = "D2"
	b.Excerpt = "活动地点：会展中心"
	p := observeDocs("杭州|地点", "上海|地点", b, a)
	if p.current.Tasks[0].SourceIDs[0] != "D1" || p.current.Tasks[1].SourceIDs[0] != "D2" {
		t.Fatal(p.current)
	}
	p.documents = []uint{105}
	p.question = "对比杭州和上海场的地点"
	if !p.comparison() {
		t.Fatal("single document comparison")
	}
}
func TestV222E04(t *testing.T) {
	a := venueFixture("杭州上海汇总.md")
	a.Excerpt = "杭州报名费用：65元，上海报名费用：80元"
	p := observeDocs("杭州|报名费用", "上海|报名费用", a)
	if p.evidence["A"]["杭州|报名费用"].text != "杭州报名费用：65元" || p.evidence["B"]["上海|报名费用"].text != "上海报名费用：80元" {
		t.Fatal(p.current)
	}
}
func TestV222E05(t *testing.T) {
	a := venueFixture("杭州上海活动.md")
	a.Excerpt += "上海出发班车。"
	p := observeDocs("杭州|举办城市", "上海|举办城市", a)
	if p.current.Tasks[1].Status == "completed" || p.cityEvidenceForTask("A", "上海", "D1", nil) {
		t.Fatal(p.current)
	}
}
func TestV222E06(t *testing.T) {
	a := venueFixture("杭州上海活动.md")
	a.Heading = "通知"
	a.Excerpt = "活动地点：会展中心"
	p := observeDocs("杭州|地点", "#2|城市", sh, a)
	next := p.current.Copy()
	next.Tasks = append(next.Tasks, chat.Task{Tool: "search_document", RequiredFacts: []string{"上海|地点"}})
	old := p.transferable(next)
	if old.Tasks[0].Status == "completed" || old.Tasks[1].Status != "completed" || p.evidence["B"]["#2|城市"].ref.DocumentID != 208 {
		t.Fatal(old)
	}
}

func TestV222E14(t *testing.T) {
	for _, label := range []string{"报名费", "报名费用", "活动报名费"} {
		for _, name := range []string{"报名费", "报名费用", "活动报名费"} {
			if !supportsFact(label, name+"为 80 元") {
				t.Fatal(label, name)
			}
		}
	}
	for label, value := range map[string]string{"地点": "活动举办地点：会展中心", "举办城市": "活动城市：武汉", "年龄要求": "报名年龄要求：18岁", "活动开始时间": "开场时刻：10:00", "报名条件": "报名资格：在校生", "最近地铁站": "最近的地铁站：西门站"} {
		if !supportsFact(label, value) {
			t.Fatal(label)
		}
	}
}
func TestV222E15(t *testing.T) {
	for _, s := range []string{"本次活动免费报名", "报名费用：0 元", "报名费：免费"} {
		if !supportsFact("报名费", s) {
			t.Fatal(s)
		}
	}
}
func TestV222E16(t *testing.T) {
	for _, s := range []string{"报名费：", "报名费待定", "报名费用未说明", "未提供报名费用", "报名费尚未公布"} {
		if supportsFact("报名费用", s) {
			t.Fatal(s)
		}
	}
}
func TestV222E17(t *testing.T) {
	for _, s := range []string{"交通费用为65元", "住宿费：80元", "报名方式为线上报名"} {
		if supportsFact("费用", s) {
			t.Fatal(s)
		}
	}
}
func TestV222E18(t *testing.T) {
	p := observeDocs("报名费", "地点", chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "报名费：65元，活动地点尚未确定。"})
	if p.current.Tasks[0].Status != "completed" || p.current.Tasks[1].Status == "completed" || p.evidence["A"]["报名费"].text != "报名费：65元" {
		t.Fatal(p.current)
	}
}

func TestMergedCitySubject(t *testing.T) {
	p := observeDocs("#1|举办城市", "#2|举办城市", hz, sh)
	p.evidence["A"]["#2|举办城市"] = p.evidence["B"]["#2|举办城市"]
	target := &chat.Task{RequiredFacts: []string{"#1|天气"}}
	if p.cityEvidenceForTask("A", "上海", "D1", target) || !p.cityEvidenceForTask("A", "杭州", "D2", target) {
		t.Fatal("mixed dependent subjects")
	}
}
