package loop

import (
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/llm"
	"context"
	"encoding/json"

	"github.com/cloudwego/eino/schema"
	"log"
	"slices"
	"strconv"
	"strings"
)

const planName = "submit_plan"
const planHint = "仅规划实际工具任务，按需并行。每项有 id,name,tool,requiredFacts 字符串数组。资料字段可写 主体|字段 或 #序号|字段；后续要使用的文档输出须声明 outputs，如 {\"m\":{\"field\":\"A|mass\",\"type\":\"number\"}}。登记原文用 bind_evidence。下游写 dependsOn:[\"T1\"] 与 inputFrom:{\"left\":\"T1.m\"}。只用工具声明的参数及真实结果。计划中的调用用 taskIds 指明任务。"

func positive(n, d int) int {
	if n > 0 {
		return n
	}
	return d
}
func planTools(defs []*schema.ToolInfo, active bool) []*schema.ToolInfo {
	return append(taskTools(defs, active), planDefinition())
}

func taskTools(defs []*schema.ToolInfo, active bool) []*schema.ToolInfo {
	out := slices.Clone(defs)
	if !active {
		return out
	}
	for i, d := range out {
		copy := *d
		if params, err := d.ToJSONSchema(); err == nil && params != nil && params.Properties != nil {
			// Schema-backed tools may share the same pointer across requests.
			params = llm.CopyParameters(params, false)
			props := params.Properties
			field, _ := schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{"taskIds": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}}}).ToJSONSchema()
			ids, _ := field.Properties.Get("taskIds")
			props.Set("taskIds", ids)
			copy.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(params)
		}
		out[i] = &copy
	}
	return out
}

var planDefinition = budget.StaticTool(planName, planHint, map[string]*schema.ParameterInfo{
	"goal": {Type: schema.String, Required: true}, "tasks": {Type: schema.Array, Required: true, ElemInfo: &schema.ParameterInfo{Type: schema.Object, SubParams: map[string]*schema.ParameterInfo{
		"id": {Type: schema.String, Required: true}, "name": {Type: schema.String, Required: true}, "tool": {Type: schema.String, Required: true}, "requiredFacts": {Type: schema.Array, Required: true, ElemInfo: &schema.ParameterInfo{Type: schema.String}}, "dependsOn": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}}, "inputFrom": {Type: schema.Object}, "outputs": {Type: schema.Object, Desc: "键为输出别名，值为 {field,type}，field 必须为本任务 requiredFacts 中的完整项，type 为 text/number/date/bool。"},
	}}},
})

type planning struct {
	files    map[uint]*fileCoverage
	registry tool.Registry
	store    *evidence.Store
	sources  map[string]map[string]bool
	outputs  map[string]map[string]boundValue
	pages    map[string]tool.TextRange

	prior      map[string]bool
	candidates []chat.Citation
	question   string
	directive  string
	documents  []uint

	current  *chat.Plan
	failures int
	enabled  bool
	emit     func(string, *chat.Plan) error
}

func (p *planning) send(kind string) error {
	if p.current == nil || p.emit == nil {
		return nil
	}
	p.current.Sequence++
	return p.emit(kind, p.current.Copy())
}
func (p *planning) canSubmit(maxReplans int) bool {
	return p.enabled && p.failures < 2 && (p.current == nil || p.current.PlanVersion <= min(2, positive(maxReplans, 2)))
}

func (p *planning) submit(ctx context.Context, req Request, engine *executor.Executor, raw string, rounds *int) tool.Result {
	c := engine.Options
	if !p.canSubmit(c.Planner.MaxReplans) {
		return tool.Result{Status: "limit", Message: "不再接受计划，请使用剩余额度完成问题。"}
	}
	allowed := map[string]bool{}
	for _, d := range req.Registry.Definitions() {
		entry, ok := req.Registry.Lookup(d.Name)
		allowed[d.Name] = ok && entry.Unavailable == ""
	}
	next, err := planner.Parse(raw, allowed, p.current, min(8, positive(c.Planner.MaxTasks, 8)), len(p.documents), req.Registry)
	if err != nil {
		p.failures++
		log.Printf("planning rejection=%s", planner.RejectionCode(err))
		return tool.Result{Status: "invalid", Message: err.Error()}
	}
	p.registry = req.Registry
	task.Transfer(next, p.current)
	if p.current == nil {
		p.prior = make(map[string]bool)
		for _, ref := range p.candidates {
			if v, ok := p.store.Source(ref.ID); ok && v == ref {
				p.prior[ref.ID] = true
			}
		}
	}
	if p.current != nil {
		p.retainPages(next)
		for _, t := range next.Tasks {
			if t.Status != "completed" {
				engine.RetireTask(t.ID)
				delete(p.outputs, t.ID)
				delete(p.sources, t.ID)
				if p.store != nil {
					p.store.Revoke(t.ID)
				}
			}
		}
	}
	task.Refresh(next)
	next.ExecutionID = req.ExecutionID
	p.current = next

	*rounds = max(*rounds, min(8, positive(c.Planner.MaxRounds, 8)))
	engine.Max = max(engine.Max, min(8, positive(c.Planner.MaxExecutions, 8)))
	engine.MaxAttempts = max(engine.MaxAttempts, positive(c.Executor.MaxPlannedAttempts, 22))
	budget.Upgrade(ctx, c.Budget.PlannedInputTokens, c.Budget.PlannedOutputTokens)
	return tool.Result{Status: "ok", Message: "计划已登记。以最新就绪任务列表为准，业务工具的 taskIds 仅含当前工具已就绪的编号。"}
}
func (p *planning) prepare(r *executor.Request) {
	if p.store != nil {
		p.store.Refresh()
	}
	if p.current == nil {
		if p.registry.Is(r.Name, tool.HistoryPage) {
			p.checkPage(r, "")
		}
		return
	}
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(r.Arguments), &args) != nil || args == nil {
		r.Reject = "工具参数必须是 JSON 对象。"
		return
	}
	if data, ok := args["taskIds"]; ok {
		if json.Unmarshal(data, &r.Tasks) != nil {
			r.Reject = "任务编号格式错误。"
			return
		}
		delete(args, "taskIds")
		raw, _ := json.Marshal(args)
		r.Arguments = string(raw)
	}
	spec, _ := p.registry.Lookup(r.Name)
	if len(r.Tasks) > len(p.current.Tasks) || len(r.Tasks) > 1 && !spec.Contract.Multiple {
		r.Reject = "请按任务分别执行，每次检索可以关联多项资料任务。"
		return
	}
	if len(r.Tasks) == 0 {
		for _, t := range p.current.Tasks {
			if t.Tool == r.Name && t.Status == "ready" {
				if len(r.Tasks) > 0 {
					r.Reject = "多个任务已就绪，请明确指定 taskIds。"
					return
				}
				r.Tasks = append(r.Tasks, t.ID)
			}
		}
	}
	if len(r.Tasks) == 0 {
		r.Reject = "没有就绪的对应任务。"
		return
	}
	seen := map[string]bool{}
	for _, id := range r.Tasks {
		if seen[id] {
			r.Reject = "任务编号重复。"
			return
		}
		seen[id] = true
		t := task.Find(p.current, id)
		if t == nil || t.Tool != r.Name || t.Status != "ready" || !task.Ready(p.current, t) {
			r.Reject = "任务未就绪或工具不匹配。"
			return
		}
		if p.registry.Is(t.Tool, tool.HistoryPage) {
			p.checkPage(r, id)
			if r.Reject != "" {
				return
			}
		}
		entry, _ := p.registry.Lookup(t.Tool)
		if validate := entry.Contract.ValidateTask; validate != nil {
			if err := validate(p.question, *t, args); err != nil {
				r.Reject = err.Error()
				return
			}
		}
		if !p.bindInputs(*t, entry, args) {
			r.Reject = "参数必须来自已完成的指定前置任务。"
			return
		}
		if len(t.InputFrom) > 0 {
			raw, _ := json.Marshal(args)
			r.Arguments = string(raw)
		}

	}
	for _, id := range r.Tasks {
		task.Find(p.current, id).Status = "running"
	}
}

// The request is immutable. Routing.Text can retain quoted tool identifiers.
func (p *planning) directiveText() string {
	if p.directive == "" && p.question != "" {
		p.directive = tool.DirectiveText(p.question)
	}
	return p.directive
}

func newPlanning(req Request, events Events) planning {
	if req.Evidence == nil {
		req.Evidence = evidence.New(req.DocumentIDs, req.Resolve)
	}
	return planning{files: requestedFiles(req), registry: req.Registry, store: req.Evidence, outputs: map[string]map[string]boundValue{}, sources: map[string]map[string]bool{}, question: req.Question, documents: slices.Clone(req.DocumentIDs), enabled: config.AgentSettings().PlanningEnabled && len(req.Registry.Definitions()) > 0, emit: events.Plan}
}

func (p *planning) observeTask(item executor.Item, timedOut bool) bool {
	if p.current == nil || item.Control != nil || item.Reject != "" {
		return false
	}
	made := false

	for _, id := range item.Tasks {
		t := task.Find(p.current, id)
		if t == nil || t.Status != "running" {
			continue
		}
		r := item.Result
		if !item.Cached {
			t.Attempts += r.Attempts
			t.Duration += r.DurationMS
		}
		t.Status = "blocked"
		if !usableResult(r) {
			if (!timedOut && item.Entry.Contract.TerminalTimeout && r.Status == "timeout" && r.Attempts > 0) || r.Status == "not_found" || r.Status == "out_of_scope" || r.Status == "unavailable" {
				t.Status = "failed"
			}
			continue
		}
		if r.TextRange != nil {
			if p.advance(id, r) {
				made = true
				if !r.Truncated {
					t.Status = "completed"
				}
			}
		} else if item.Entry.Contract.Category != tool.Documents {
			t.Status = "completed"
			made = true
		}
		if r.SourceRef != "" && !slices.Contains(t.SourceIDs, r.SourceRef) {
			t.SourceIDs = append(t.SourceIDs, r.SourceRef)
		}

	}
	return made
}

func (p *planning) hint() string {
	if p.current == nil && p.failures >= 2 {
		return "\n计划未被接受，submit_plan 已停用。直接使用本轮可用的业务工具，不传 taskIds。依据本轮真实结果继续。"
	}
	if p.current == nil && len(p.candidates) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n本轮任务状态由服务端核定。保留已确认字段，撤销、冲突和缺失分别说明，不跨主体推断。")
	if p.current != nil {
		for _, t := range p.current.Tasks {
			b.WriteString("\n" + t.ID + " " + t.Status + " " + strings.Join(t.SourceIDs, ","))
			if t.Status == "ready" {
				b.WriteString(" " + t.Tool + " " + strconv.Quote(strings.Join(t.RequiredFacts, "、")))
			}
			if h := p.pages[t.ID]; h.Truncated {
				b.WriteString(" 原文未读完，额度允许时续读 turnId=" + h.TurnID + " offset=" + strconv.Itoa(h.NextOffset) + "，不得推断未读部分。")
			}
		}
	}
	if p.store != nil {
		for _, v := range p.store.Snapshot() {
			if b.Len() > 1800 {
				break
			}
			b.WriteString("\n" + v.TaskID + " " + v.ID + " " + string(v.State) + " " + v.Source)
		}
	}
	return b.String()
}
