package document

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/tool"
	"context"

	"regexp"

	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// A file name suffix can identify a source, never its most recent version.
var namedSuffix = regexp.MustCompile(`^请?(?:按照?|根据)最新的?([\p{Han}]{2,12}?)(?:[，,：: ]|[里中的]|查询?|确认|核对|回答)`)

// A named source can still be required when catalog access is forbidden.
var namedAnswer = regexp.MustCompile(`(?:^|[，,。；;！？!?\n])\s*请?(?:根据|依据|按照?)\s*《[^《》\n]+》\s*回答`)

const Name = "search_document"

// SourcePolicy separates required evidence from a non-binding retrieval hint.
// A named tool ban also prevents catalog access.
func (d *Search) SourcePolicy(ctx context.Context, route tool.Routing) (required, preferred bool) {
	if route.Document == tool.Forbidden {
		return false, false
	}
	required = ExplicitReference(route) || len(d.ids) > 0 && route.LineSourceLookup()
	if route.Tools[Name] == tool.Forbidden {
		return required || namedAnswer.MatchString(route.Text), false
	}
	if required || d.NamesSource(ctx, route.Text) {
		return true, true
	}
	if len(d.ids) == 0 {
		return false, false
	}
	p := config.AgentSettings().PrefixCache
	q := route.Text
	return false, p.Enabled && p.StableInstructions && startsWithLookup(q) || strings.Contains(q, "引用") && (strings.Contains(q, "逐项") || strings.Contains(q, "分别") || strings.Contains(q, "对应资料"))
}

// 每次发送只暴露本轮可用的搜索。显式询问空范围时保留上传或重选提示。
func (d *Search) Entry(question string) tool.Entry {
	return d.EntryFor(question, tool.ParseRouting(question))
}

func (d *Search) EntryFor(question string, route tool.Routing) tool.Entry {
	d.compareFiles = route.OrParse(question).Files.Compare
	action := d.Execute
	cfg := config.AgentSettings()
	if cfg.ParallelEnabled && cfg.DocumentParallelEnabled {
		action = d.candidates
	}
	entry := newEntry(action, d.ids, d.progress)
	if len(d.ids) == 0 && !ExplicitReference(route) {
		entry.Unavailable = "本轮没有可查资料。"
	}
	entry.Exhausted = func() bool { return d.exhausted }
	return entry
}

func New(search func(context.Context, Query) tool.Result) tool.Entry {
	return newEntry(search, nil, nil)
}

func newEntry(search func(context.Context, Query) tool.Result, scope []uint, progress func(Query) string) tool.Entry {
	return tool.Entry{
		Contract:   tool.Contract{OperationKey: operationKey, Guide: "按资料回答或比较文件时先用 search_document，coverage 兼顾各文件，搜索词可加入同义表达，缺少证据可换词或查相邻段。按原文编号引用。计划中返回文档后单独用 bind_evidence 绑定各任务的字段及原值。", Category: tool.Documents, Label: "查资料", Multiple: true},
		Definition: definition(),
		Prepare: func(raw string) (tool.Call, tool.Result) {
			query, result := ParseArguments(raw)
			if result.Status != "" {
				return tool.Call{}, result
			}

			label := "正在查找相关资料"
			if progress != nil {
				label = progress(query)
			}
			return tool.Call{
				DocumentIDs: query.IDs, RequiredFields: query.RequiredFields, Key: tool.ArgumentsKey{Text: query.cacheKey(scope)}, Input: query.label(),
				Progress: label,
				Execute: func(ctx context.Context, _ int) tool.Result {
					defer metrics.From(ctx).Track(metrics.Document)()
					result := search(ctx, query)
					metrics.From(ctx).RAGSections(len(result.Documents))
					return result
				},
			}, tool.Result{}
		},
		Step: func(call tool.Call, result tool.Result) (string, string) {
			if result.Status == "ok" {
				return call.Input, "命中 " + strconv.Itoa(len(result.Documents)) + " 段"
			}
			return call.Input, ""
		},
	}
}

func startsWithLookup(question string) bool {
	q := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(question), "请"), "先")
	return strings.HasPrefix(q, "从资料查") || strings.HasPrefix(q, "从文档查")
}

var definition = budget.StaticTool(Name, "搜索本轮资料。关键词和相邻请求互斥。相邻示例 {\"documentIds\":[\"12\"],\"sectionId\":34,\"contextRadius\":1}，不传 query 或 strategy。", map[string]*schema.ParameterInfo{
	"query":          {Type: schema.String, Desc: "关键词搜索必填，各子问题用空格分开。"},
	"requiredFields": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "仅逐文件核对时声明每份所需字段，范围取 documentIds 或本轮资料。随后用 bind_evidence 按文件绑定。"},
	"documentIds":    {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "文件 ID 数组，取 documentId 或清单的 id。相邻限一个文件。"},
	"strategy":       {Type: schema.String, Enum: []string{"coverage", "relevance"}, Desc: "默认 coverage 跨文件，relevance 按相关性。"},
	"sectionId":      {Type: schema.Integer, Desc: "相邻查询填原段落 sectionId。"},
	"contextRadius":  {Type: schema.Integer, Desc: "读取前后各几段，0 至 2，默认 1。仅在查看相邻段落时提供。"},
})
