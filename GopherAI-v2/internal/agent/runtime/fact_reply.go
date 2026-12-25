package runtime

import (
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/document"
	"GopherAI/internal/tools/weather"
	"regexp"
	"strings"
)

type scheduleReply struct {
	lines               []string
	weather, supplement bool
}

var protectedClaim = regexp.MustCompile(`(?i)举办城市|活动城市|举办地|开场|开始时间|地铁|车站|天气|降水|[0-9０-９一二三四五六七八九十]+\s*(?:[:：点时])|check[ -]?in|venue|metro`)

// A narrow closed question needs no free-form supplement. Unrecognized requests
// (e.g. directions, other fields, or advice) still get a generation pass.
var scheduleWords = regexp.MustCompile(`请|先|制定|任务|计划|分别|核对|根据|资料|文档|活动|会议|通知|举办城市|城市|签到|开场|最近|地铁站|时间|何时|几点|哪个|哪一站|哪里|什么|多少|现在|当前|实时|天气|如何|怎样|怎么样|情况|的|再|查|询|告诉我|及|与|和|并|是|了|[、，,。.？?\s]`)

func scheduleAnswer(q string, facts loop.FactSnapshot, scope []uint) scheduleReply {
	comparePair := len(scope) == 2 && scope[0] != scope[1] && strings.Contains(q, "两份") && document.AsksForComparison(q)
	var answer scheduleReply
	var focused bool
	seen := map[planner.Requirement]bool{}
	for _, item := range facts.Entries() {
		r := item.Requirement
		if seen[r] {
			continue
		}
		seen[r] = true
		switch r.Field {
		case "签到时间", "最近地铁站":
			focused = true
		case "举办城市":
			focused = focused || item.TaskID != "" && strings.Contains(q, "举办城市") || scheduleWords.ReplaceAllString(q, "") == ""
		case "开场时间":
		default:
			answer.supplement = true
			continue
		}
		label := r.Subject + r.Field
		var cite strings.Builder
		for _, src := range item.Sources {
			cite.WriteString("[" + src.ID + "]")
		}
		var line string
		switch item.Status {
		case planner.Confirmed:
			line = label + "为" + item.Value
			// Only the same resolved field from both authorized files proves agreement.
			if comparePair && r.Ordinal == 0 {
				var first, second bool
				for _, src := range item.Sources {
					first = first || src.DocumentID == scope[0]
					second = second || src.DocumentID == scope[1]
				}
				if first && second {
					line = label + "一致，均为" + item.Value
				} else {
					line += cite.String() + "，无法确认两份资料是否一致"
					cite.Reset()
				}
			}
		case planner.Conflict:
			line = label + "存在冲突，无法确认"
		case planner.Withdrawn:
			line = label + "已撤销，当前值无法确认"
		default:
			line = "本轮资料未找到" + label + "，无法确认"
		}
		answer.lines = append(answer.lines, line+cite.String()+"。")
	}
	if !focused {
		return scheduleReply{}
	}
	answer.weather = weather.Requested(q)
	answer.supplement = answer.supplement || scheduleWords.ReplaceAllString(q, "") != ""
	return answer
}
