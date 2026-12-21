package task

import (
	"GopherAI/internal/domain/chat"
	"slices"
	"strings"
)

func Find(p *chat.Plan, id string) *chat.Task {
	for i := range p.Tasks {
		if p.Tasks[i].ID == id {
			return &p.Tasks[i]
		}
	}
	return nil
}
func Ready(p *chat.Plan, t *chat.Task) bool {
	for _, id := range t.DependsOn {
		dep := Find(p, id)
		if dep == nil || dep.Status != "completed" {
			return false
		}
	}
	return true
}
func Refresh(p *chat.Plan) {
	for i := range p.Tasks {
		t := &p.Tasks[i]
		if t.Status == "completed" || t.Status == "failed" || t.Status == "running" {
			continue
		}
		t.Status = "blocked"
		if Ready(p, t) {
			t.Status = "ready"
		}
	}
}
func Transfer(p, prev *chat.Plan) {
	if prev == nil {
		return
	}
	for range p.Tasks {
		for i := range p.Tasks {
			t := &p.Tasks[i]
			old := Find(prev, t.ID)
			if old == nil || old.Status != "completed" || !slices.Equal(old.DependsOn, t.DependsOn) || !Ready(p, t) {
				continue
			}
			same := len(t.InputFrom) == len(old.InputFrom)
			for k, v := range t.InputFrom {
				same = same && old.InputFrom[k] == v
			}
			if same {
				t.Status = "completed"
				t.SourceIDs = slices.Clone(old.SourceIDs)
			}
		}
	}
}
func Complex(q string) bool {
	return strings.ContainsAny(q, "，；、") || contains(q, "比较", "对比", "分别", "同时", "然后", "再查", "并查", "两地", "汇总", "以及", "和", "多个")
}
func contains(q string, terms ...string) bool {
	for _, t := range terms {
		if strings.Contains(q, t) {
			return true
		}
	}
	return false
}
