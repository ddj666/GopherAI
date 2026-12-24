package loop

import (
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"context"
	"encoding/json"
	"errors"
	"github.com/cloudwego/eino/schema"
	"slices"
	"strconv"
	"strings"
)

const planName = "submit_plan"
const planHint = "仅列实际工具任务，每项必须含 id(T1等)、name、tool、requiredFacts 字符串数组。不要规划输出或总结。文档任务区分两种需求。多对象分别查询或对比时，按对象建任务，每个对象一个任务，每个字段都用 主体|字段 如 广州|报名费用，未知名称用文件序号 #1|字段、#2|字段。若只要求汇总不同事实且不要求逐对象比较，每个字段建一个无主体任务，全范围找，不要对每个文件重复分配。地点搜索使用活动地点，不能拿举办城市代替完整场馆。一次 coverage 搜索的 taskIds 包含所有相关任务编号。天气每城一个任务，问题明示城市用 requiredFacts=[城市名]，必须独立查询，不能设置 dependsOn 或 inputFrom，不能因为资料缺失放弃天气；从资料确认城市时必须先查举办城市，每个天气任务依赖相应资料任务，填 dependsOn=[T1]、inputFrom={\"city\":\"T1.city\"}，取证后带 sourceRef。未能查全的字段只补查一次，不妨碍独立任务。"

func positive(n, d int) int {
	if n > 0 {
		return n
	}
	return d
}
func planTools(defs []*schema.ToolInfo, active bool) []*schema.ToolInfo {
	out := slices.Clone(defs)
	for i, d := range out {
		if !active {
			break
		}
		copy := *d
		if params, err := d.ToJSONSchema(); err == nil && params != nil && params.Properties != nil {
			// Derive the extended schema from a fresh parameter map.
			props := params.Properties
			field, _ := schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{"taskIds": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}}}).ToJSONSchema()
			ids, _ := field.Properties.Get("taskIds")
			props.Set("taskIds", ids)
			copy.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(params)
		}
		out[i] = &copy
	}
	return append(out, &schema.ToolInfo{Name: planName, Desc: planHint, ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"goal": {Type: schema.String, Required: true}, "tasks": {Type: schema.Array, Required: true, ElemInfo: &schema.ParameterInfo{Type: schema.Object, SubParams: map[string]*schema.ParameterInfo{
			"id": {Type: schema.String, Required: true}, "name": {Type: schema.String, Required: true}, "tool": {Type: schema.String, Required: true}, "requiredFacts": {Type: schema.Array, Required: true, ElemInfo: &schema.ParameterInfo{Type: schema.String}}, "dependsOn": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}}, "inputFrom": {Type: schema.Object},
		}}},
	})})
}

type planning struct {
	// A global tool deadline interrupts the plan. Only a tool-local timeout is a failed attempt.
	workExpired bool
	facts       FactSnapshot
	candidates  []chat.Citation
	resolve     func(string) *chat.Citation
	question    string
	documents   []uint
	evidence    map[string]map[string]factEvidence
	turns       map[string]map[string]bool
	observed    map[string]string
	current     *chat.Plan
	failures    int
	enabled     bool
	emit        func(string, *chat.Plan) error
}

func (p *planning) send(kind string) error {
	if p.current == nil || p.emit == nil {
		return nil
	}
	p.current.Sequence++
	return p.emit(kind, p.current.Copy())
}
func (p *planning) submit(ctx context.Context, req Request, engine *executor.Executor, raw string, rounds *int) tool.Result {
	c := engine.Options
	if !p.enabled || p.failures >= 2 || p.current != nil && p.current.PlanVersion > min(2, positive(c.Planner.MaxReplans, 2)) {
		return tool.Result{Status: "limit", Message: "不再接受计划，请使用剩余额度完成问题。"}
	}
	allowed := map[string]bool{}
	for _, d := range req.Registry.Definitions() {
		entry, ok := req.Registry.Lookup(d.Name)
		allowed[d.Name] = ok && entry.Unavailable == ""
	}
	next, err := planner.Parse(raw, allowed, p.current, min(8, positive(c.Planner.MaxTasks, 8)), len(p.documents))
	if err == nil {
		if name := planner.SingleSession(p.question); name != "" {
			for subject := range subjects(next) {
				if !(planner.LocalFact{Owner: name}).Matches(planner.Requirement{Subject: subject}) {
					err = errors.New("资料任务主体与用户询问的场次不符。")
					break
				}
			}
		}
	}
	if err == nil {
		err = planner.ValidateScheduleScope(next.Tasks, p.question, len(p.documents))
	}
	if err == nil && p.comparison() {
		err = planner.ValidateComparison(next.Tasks)
	}
	if err == nil {
		planner.ScopeWeatherInputs(next.Tasks, req.Question)
		err = planner.ValidateWeatherDependencies(next.Tasks, req.Question, allowed["get_weather"])
	}
	if err != nil {
		p.failures++
		return tool.Result{Status: "invalid", Message: err.Error()}
	}
	if p.evidence == nil {
		p.evidence = map[string]map[string]factEvidence{}
		p.turns = map[string]map[string]bool{}
		p.observed = map[string]string{}
	}
	task.Transfer(next, p.transferable(next))
	for _, t := range next.Tasks {
		if t.Status != "completed" {
			delete(p.evidence, t.ID)
			delete(p.observed, t.ID)
			delete(p.turns, t.ID)
		}
	}
	task.Refresh(next)
	next.ExecutionID = req.ExecutionID
	p.current = next
	p.refreshFacts()
	*rounds = max(*rounds, min(8, positive(c.Planner.MaxRounds, 8)))
	engine.Max = max(engine.Max, min(8, positive(c.Planner.MaxExecutions, 8)))
	engine.MaxAttempts = max(engine.MaxAttempts, positive(c.Executor.MaxPlannedAttempts, 22))
	budget.Upgrade(ctx, c.Budget.PlannedInputTokens, c.Budget.PlannedOutputTokens)
	return tool.Result{Status: "ok", Message: "计划已登记。按依赖执行，在业务工具参数中传 taskIds。"}
}
func (p *planning) prepare(r *executor.Request) {
	if p.current == nil {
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
	if len(r.Tasks) > len(p.current.Tasks) || len(r.Tasks) > 1 && r.Name != "search_document" {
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
	for _, id := range r.Tasks {
		t := task.Find(p.current, id)
		if t == nil || t.Tool != r.Name || t.Status != "ready" || !task.Ready(p.current, t) {
			r.Reject = "任务未就绪或工具不匹配。"
			return
		}
		if t.Tool == "get_weather" && t.InputFrom["city"] == "" {
			var value string
			if json.Unmarshal(args["city"], &value) != nil || location.ParseWeatherTargets(p.question).Rejects(value) || location.CitySource(value, p.question, nil) == location.OriginDocument {
				r.Reject = "资料天气必须绑定前置城市任务。"
				return
			}
		}
		if t.Tool == "get_weather" && t.InputFrom["city"] == "" && len(t.RequiredFacts) == 1 {
			expected := strings.TrimSpace(t.RequiredFacts[0])
			var city string
			if expected != "" && strings.Contains(t.Name, expected) && strings.Contains(p.question, expected) && !strings.Contains("城市天气温度湿度风速实时天气", expected) {
				if json.Unmarshal(args["city"], &city) != nil || strings.TrimSuffix(city, "市") != strings.TrimSuffix(expected, "市") {
					r.Reject = "城市与任务指定目标不一致。"
					return
				}
			}
		}
		for key, origin := range t.InputFrom {
			dep := task.Find(p.current, strings.Split(origin, ".")[0])
			var value string
			if dep == nil || json.Unmarshal(args[key], &value) != nil || value == "" || (key != "city" || dep.Tool != "search_document") && !strings.Contains(p.observed[dep.ID], value) {
				r.Reject = "参数缺少对应前置结果，请先补查。"
				return
			}
			if key == "turnId" && !p.turns[dep.ID][value] {
				r.Reject = "请使用前置历史检索实际返回的完整轮次编号。"
				return
			}
			if key == "city" && dep.Tool == "search_document" {
				var source string
				_ = json.Unmarshal(args["sourceRef"], &source)
				if !p.cityEvidenceForTask(dep.ID, value, source, t) {
					r.Reject = "城市需要引用对应前置任务的真实资料。"
					return
				}
			}
		}
	}
	for _, id := range r.Tasks {
		task.Find(p.current, id).Status = "running"
	}
}
func newPlanning(req Request, events Events) planning {
	return planning{resolve: req.Resolve, question: req.Question, documents: slices.Clone(req.DocumentIDs), enabled: config.AgentSettings().PlanningEnabled && (task.Complex(req.Question) || strings.Contains(req.Question, "制定计划") || strings.Contains(req.Question, "任务计划")), emit: events.Plan}
}

func (p *planning) observeTask(item executor.Item) bool {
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
		if r.Status != "ok" {
			if (!p.workExpired && t.Tool == "get_weather" && r.Status == "timeout" && r.Attempts > 0) || r.Status == "not_found" || r.Status == "out_of_scope" || r.Status == "unavailable" {
				t.Status = "failed"
			}
			continue
		}
		if p.evidence[id] == nil {
			p.evidence[id] = map[string]factEvidence{}
		}
		add := func(field, value, source string) {
			if strings.TrimSpace(value) == "" || p.evidence[id][field].text != "" {
				return
			}
			p.evidence[id][field] = factEvidence{text: value}
			p.observed[id] += "\n" + value
			if source != "" && !slices.Contains(t.SourceIDs, source) {
				t.SourceIDs = append(t.SourceIDs, source)
			}
			made = true
		}
		switch item.Name {
		case "get_weather":
			if len(r.Data) > 0 && strings.TrimSpace(strings.Join(r.Data, "")) != "" {
				add("observation", item.Call.Input+" "+strings.Join(r.Data, " "), r.SourceRef)
			}
		case "search_history":
			for _, h := range r.History {
				if h.Excerpt != "" {
					turnID := strconv.FormatUint(uint64(h.TurnID), 10)
					if p.turns[id] == nil {
						p.turns[id] = map[string]bool{}
					}
					p.turns[id][turnID] = true
					add("history:"+turnID, turnID+" "+h.Excerpt, "")
				}
			}
		case "expand_turn", "describe_image":
			add("content", strings.Join(r.Data, " "), "")
		}
		if item.Name != "search_document" && len(p.evidence[id]) > 0 {
			t.Status = "completed"
		}
	}
	return made
}

func (p *planning) hint() string {
	if p.current == nil && p.failures >= 2 {
		return "\n计划未被接受，submit_plan 已停用。直接使用本轮可用的业务工具，不传 taskIds。先检索用户所问字段，再凭核实的来源查询天气。"
	}
	if p.current == nil && len(p.facts.order) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n本轮任务状态由服务端核定。保留已确认字段，撤销、冲突和缺失分别说明，不跨主体推断。")
	if p.current != nil {
		for _, t := range p.current.Tasks {
			b.WriteString("\n" + t.ID + " " + t.Status + " " + strings.Join(t.SourceIDs, ","))
		}
	}
	return b.String() + p.facts.hint()
}

func supportsFact(field, text string) bool { return planner.MatchFactField(field, text) }

// The first action is unambiguous only if all ready work is document lookup.
// Preserve the plan tool's taskIds schema, and release the choice after one try.
func (p *planning) scheduleLookupOnly() bool {
	if p.current == nil || p.current.PlanVersion != 1 || len(p.candidates) > 0 || (!checkinQuestion.MatchString(p.question) && !metroQuestion.MatchString(p.question)) {
		return false
	}
	ready := false
	for _, t := range p.current.Tasks {
		if t.Status != "ready" {
			continue
		}
		if t.Tool != "search_document" || t.Attempts > 0 {
			return false
		}
		ready = true
	}
	return ready
}
