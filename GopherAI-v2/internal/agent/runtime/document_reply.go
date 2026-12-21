package runtime

import (
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"regexp"
	"strings"
)

var fieldOnly = regexp.MustCompile(`(?:请|帮我|查询|查一下|查|问|根据|通知|资料|文档|当前|现在|本次|活动|报名费用?|收费|场|的|和|与|及|、|是|多少|什么|地点|哪里|在哪|开场时间|几点开始|几点开场|时间|何时开始|分别|并|标注来源|注明来源|给出来源|[ ，,。？?])`)

// Do not reconstruct facts from the citation registry here. Mixed requests
// retain the model path and receive the same bounded field summary.
func checkedDocumentReply(q string, facts loop.FactSnapshot, steps []chat.ToolStep) string {
	for _, s := range steps {
		if s.Name != "search_document" {
			return ""
		}
	}
	name := facts.Subject
	if fieldOnly.ReplaceAllString(strings.ReplaceAll(q, name, ""), "") != "" {
		return ""
	}
	prefix := ""
	if name != "" {
		prefix = name + "场"
	}
	var lines []string
	for _, label := range []string{"报名费用", "活动地点", "开场时间"} {
		f, ok := facts.Find(label)
		if !ok {
			if label == "报名费用" && strings.Contains(q, "报名费") || label == "活动地点" && strings.Contains(q, "地点") || label == "开场时间" && strings.Contains(q, "时间") {
				return ""
			}
			continue
		}
		if label == "活动地点" && f.Status == planner.Confirmed {
			return ""
		}
		cite := ""
		if len(f.Sources) > 0 {
			cite = "[" + f.Sources[0].ID + "]"
		}
		switch f.Status {
		case planner.Confirmed:
			if label == "开场时间" && !clockValue.MatchString(f.Value) {
				return ""
			}
			lines = append(lines, prefix+label+"为"+f.Value+cite+"。")
		case planner.Missing:
			lines = append(lines, "本轮资料未找到"+prefix+label+"，无法确认。")
		case planner.Withdrawn:
			policy := "原报名费标准已作废"
			if strings.Contains(f.Text, "免费") || strings.Contains(f.Text, "免报名费") {
				policy = "免费报名已取消"
			}
			lines = append(lines, prefix+policy+"，当前报名费用无法确认"+cite+"。")
		case planner.Conflict:
			lines = append(lines, prefix+label+"存在冲突，无法确认，请核对生效通知。")
		}
	}
	return strings.Join(lines, "\n")
}

var clockValue = regexp.MustCompile(`^[0-2]?\d[:：][0-5]\d$`)
