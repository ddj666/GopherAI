package loop

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"

	"github.com/cloudwego/eino/schema"
)

const bindName = "bind_evidence"

var bindDef = func() func() *schema.ToolInfo {
	fields := map[string]*schema.ParameterInfo{}
	for _, k := range []string{"subject", "taskId", "field", "sourceId", "value", "type", "unit", "excerpt", "subjectEvidence", "valueEvidence", "sourceField", "fieldEvidence", "requestEvidence"} {
		fields[k] = &schema.ParameterInfo{Type: schema.String, Required: k == "field" || k == "sourceId" || k == "type" || k == "value"}
	}
	return budget.StaticTool(bindName, "需要计算、结构化比较或传递文档字段时单独提交。分别提取主体、字段和值。field 表示任务字段，解释有别于原文时另传 sourceField 原始标签，用于后续操作时用 fieldEvidence 标出原文标签依据，用 requestEvidence 提供含任务字段的用户原话。使用 D 编号及能证明归属的最短完整原句或表格行，在 excerpt 填连续原文，或分别填 subjectEvidence、valueEvidence 两个原文片段（后者须含字段和值）。保留单位，type 为 number/text/date/bool。计划内填 taskId，subject 与 field 分开。返回 F 编号，仅 confirmed 可用。普通问答无需登记。", map[string]*schema.ParameterInfo{
		"requiredFields": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "逐份核对时补充本轮各文件的全部字段，可与事实一同登记，不用重复检索。"},
		"summarySources": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "仅逐份摘要且无指定字段时单独提交各文件的 D 编号。"},
		"facts":          {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.Object, SubParams: fields}}})
}()

func bindRequest(store *evidence.Store, raw string, allowed func(*evidence.Binding) bool, p *planning) (tool.Result, bool) {
	var params struct {
		Facts                          []evidence.Binding
		RequiredFields, SummarySources []string
	}
	bad := tool.Invalid(tool.InvalidArgument, "证据必须属于本轮检索与对应任务，使用真实编号和逐字摘录。")
	if len(raw) > 16384 || !tool.DecodeStrictJSON(raw, &params) {
		return bad, false
	}
	if len(params.SummarySources) > 0 {
		if p == nil || p.current != nil || len(params.RequiredFields)+len(params.Facts) > 0 || len(params.SummarySources) > 80 {
			return bad, false
		}
		return p.bindSummaries(params.SummarySources)
	}
	if len(params.RequiredFields) > 0 {
		if p == nil || len(p.files) == 0 || !tool.ValidFields(params.RequiredFields) {
			return bad, false
		}
		if len(params.Facts) == 0 {
			changed := p.declareFields(params.RequiredFields)
			return tool.Result{Status: "ok", Message: "已登记逐文件核对要求。"}, changed
		}
	}
	for i := range params.Facts {
		if _, exists := store.Source(params.Facts[i].Source); !exists {
			return tool.Invalid(tool.SourceNotFound, "请在授权范围内重新检索并使用本轮返回的来源。"), false
		}
		if !allowed(&params.Facts[i]) {
			return tool.Invalid(tool.PermissionDenied, "当前任务不能使用此来源。"), false
		}
	}
	facts, changed, e := store.BindBatch(params.Facts)
	if e == evidence.ErrIncompleteNumber {
		return tool.Invalid(tool.IncompleteNumber, e.Error()), false
	}
	if e != nil {
		return bad, false
	}
	if len(params.RequiredFields) > 0 {
		changed = p.declareFields(params.RequiredFields) || changed
	}
	r := tool.Result{Status: "ok"}
	for _, f := range facts {
		r.BindingIDs = append(r.BindingIDs, f.ID)
		if f.State == evidence.Conflict {
			r.Feedback(tool.EvidenceConflict)
			r.Field, r.TaskID = f.Field, f.TaskID
			r.Message = "同一字段有冲突，请补查来源或说明差异。"
		} else if f.State == evidence.Candidate && r.ErrorCode == "" {
			r.Feedback(tool.AmbiguousEvidence)
			r.Field, r.TaskID = f.Field, f.TaskID
			r.Message = "请分别提交能证明主体和值对应关系的原文，保留必要的行和表头。"
		}
		r.Data = append(r.Data, f.ID+" "+string(f.State)+" "+f.Field+" (原文 "+f.LiteralField()+") "+f.Value+f.Unit+" ["+f.Source+"]")
	}
	return r, changed
}

// Commit task associations only after the complete input batch was
// validated. A candidate or conflict can never complete a task.
func (p *planning) bind(raw string) (tool.Result, bool) {
	res, changed := bindRequest(p.store, raw, p.accept, p)
	if res.Status == "ok" {
		for _, id := range res.BindingIDs {
			f, live := p.store.Get(id)
			if live && !f.SupportsUse(p.directiveText()) && res.ErrorCode == "" {
				res.Feedback(tool.AmbiguousEvidence)
				res.Field, res.TaskID = f.Field, f.TaskID
				res.Message = "原文字段已定位，解释字段尚不可用。请补齐请求与字段依据。"
			}
			if p.current == nil || !live || f.State != evidence.Confirmed || !p.prior[f.Source] {
				continue
			}
			if p.sources[f.TaskID] == nil {
				p.sources[f.TaskID] = map[string]bool{}
			}
			p.sources[f.TaskID][f.Source] = true
		}
	}
	return res, changed
}
