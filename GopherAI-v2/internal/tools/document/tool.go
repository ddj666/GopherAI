package document

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/tool"
	documentpolicy "GopherAI/internal/domain/document"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const Name = "search_document"

// 明确要求逐项给出来源时，只有存在可查资料才默认使用资料引用。
func (d *Search) Prefer(ctx context.Context, question string) bool {
	if len(d.ids) > 0 && strings.Contains(question, "查") &&
		(strings.Contains(question, "地铁") || strings.Contains(question, "车站") || strings.Contains(question, "公交")) &&
		(strings.Contains(question, "上一轮") || strings.Contains(question, "之前") || strings.Contains(question, "前面")) {
		if err := d.loadNames(ctx); err == nil {
			for _, file := range d.names {
				if strings.Contains(file.FileName, "交通") || strings.Contains(file.FileName, "路线") {
					return true
				}
			}
		}
	}
	return ExplicitReference(question) || (len(d.ids) > 0 && strings.Contains(question, "引用") &&
		(strings.Contains(question, "逐项") || strings.Contains(question, "分别") || strings.Contains(question, "对应资料"))) || d.NamesSource(ctx, question)
}

// 每次发送只暴露本轮可用的搜索。显式询问空范围时保留上传或重选提示。
func (d *Search) Entry(question string) tool.Entry {
	d.compareFiles = documentpolicy.AsksForComparison(question)
	// 单项有无核对允许一次全范围换词，比较、复合提问保留定向补查。
	d.singleCheck = (strings.Contains(question, "文档有没有") || strings.Contains(question, "资料有没有")) &&
		!strings.ContainsAny(strings.TrimRight(question, "？?。"), "和与及或并、，,；;？?") && !strings.Contains(question, "分别") && !strings.Contains(question, "对比")
	action := d.Execute
	cfg := config.AgentSettings()
	if cfg.ParallelEnabled && cfg.DocumentParallelEnabled {
		action = d.candidates
	}
	entry := newEntry(action, d.ids)
	if len(d.ids) == 0 && !ExplicitReference(question) {
		entry.Unavailable = "本轮没有可查资料。"
	}
	entry.Exhausted = func() bool { return d.exhausted }
	return entry
}

func New(search func(context.Context, Query) tool.Result) tool.Entry {
	return newEntry(search, nil)
}

func newEntry(search func(context.Context, Query) tool.Result, scope []uint) tool.Entry {
	return tool.Entry{
		Definition: &schema.ToolInfo{
			Name: Name,
			Desc: "搜索本轮资料。关键词和相邻请求互斥。相邻示例 {\"documentIds\":[\"12\"],\"sectionId\":34,\"contextRadius\":1}，不传 query 或 strategy。",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"query":         {Type: schema.String, Desc: "关键词搜索必填，各子问题用空格分开。"},
				"documentIds":   {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "文件 ID 数组，取 documentId 或清单的 id。相邻限一个文件。"},
				"strategy":      {Type: schema.String, Enum: []string{"coverage", "relevance"}, Desc: "默认 coverage 跨文件，relevance 按相关性。"},
				"sectionId":     {Type: schema.Integer, Desc: "相邻查询填原段落 sectionId。"},
				"contextRadius": {Type: schema.Integer, Desc: "读取前后各几段，0 至 2，默认 1。仅在查看相邻段落时提供。"},
			}),
		},
		Prepare: func(raw string) (tool.Call, tool.Result) {
			query, result := ParseArguments(raw)
			if result.Status != "" {
				return tool.Call{}, result
			}
			return tool.Call{
				Key: tool.ArgumentsKey{Text: query.cacheKey(scope)}, Input: query.label(),
				Progress: "正在查找相关资料", LogDetails: fmt.Sprintf("document_ids=%v section_id=%d", query.IDs, query.SectionID),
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
