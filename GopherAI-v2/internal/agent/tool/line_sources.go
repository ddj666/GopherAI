package tool

import (
	"regexp"
)

var perLine = regexp.MustCompile(`(?:逐行|每(?:一)?行)(?:都|分别)?(?:标注|注明|标明|给出|附上)(?:各自|对应)?的?(?:来源|出处|原文编号)`)
var otherAction = regexp.MustCompile(`计划|规划|历史|之前|上轮|图片|对比|比较|分别查|逐份|不用|不要|禁止|无需|不必|别用|如何|怎么写|解释|示例|翻译`)

// LineSourceLookup distinguishes a factual lookup with a formatting clause
// from a multi-action plan or a question about Markdown syntax.
func (r Routing) LineSourceLookup() bool {
	return r.Document != Forbidden && !r.Context.ExcludeDocumentEvidence && r.History != Required && !r.RequiredTool() && !r.ToolContext &&
		r.Format.LineSource && !otherAction.MatchString(r.Text)
}
