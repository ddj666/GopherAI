package loop

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/response"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	modelusage "GopherAI/internal/llm"
	"context"
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const deferAnswer = "<DEFER_LONG_ANSWER>"
const maxToolRounds = 5

type Request struct {
	Evidence              *evidence.Store
	Route                 tool.Routing
	Resolve               func(string) *chat.Citation
	DocumentIDs           []uint
	Question, ExecutionID string
	RequestID             string
	Messages              []*schema.Message
	AllowDirectReuse      bool
	Stream                bool
	Registry              tool.Registry
	FirstTool             func(context.Context) string
}

type Events struct {
	Returned  func(string) error
	StartTool func(id, name, input, message string) error
	Plan      func(string, *chat.Plan) error
	Progress  func(stage, input, message string) error
	Step      func(chat.ToolStep) error
}

func (e Events) ReportProgress(ctx context.Context, stage, input, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.Progress != nil {
		return e.Progress(stage, input, message)
	}
	return nil
}

type Result struct {
	Payloads        []tool.Result
	CanReview       bool
	ReviewDirect    bool
	Derived         []response.DerivedBlock
	FitFinal        func([]*schema.Message) []*schema.Message
	HistoryNotice   string
	Direct          bool
	MissingEvidence bool
	MissingFiles    []string
	PendingTasks    []string
	PartialSources  []chat.Citation
	Invalid         map[string]bool
	Facts           []evidence.Fact
	Messages        []*schema.Message
	Reusable        *schema.Message
	AnswerInput     int
	LastContent     string
}

func Run(ctx context.Context, withTools model.ToolCallingChatModel, req Request, events Events) (out Result, runErr error) {
	stats := metrics.Completion{Reason: "model_complete"}
	defer func() {
		switch {
		case ctx.Err() != nil:
			stats.Reason = "cancelled"
		case runErr != nil:
			stats.Reason = "error"
		}
		metrics.From(ctx).Complete(stats)
	}()
	req.Route = req.Route.OrParse(req.Question)
	requestID, registry := req.RequestID, req.Registry
	settings := config.AgentSettings()
	work, cancel := workContext(ctx, settings.FinalReserveSeconds)
	defer cancel()
	timedOut := false
	planDisabled := false
	revoked := map[string]bool{}

	firstDefs := registry.Definitions()
	plan := newPlanning(req, events)
	if plan.files != nil {
		req.Route.Document = tool.Required
	}
	preferred := ""
	if req.FirstTool != nil && work.Err() == nil {
		name := req.FirstTool(work)
		if entry, available := registry.Lookup(name); available && entry.Unavailable == "" {
			preferred = name
		}
	}
	prefix := settings.PrefixCache
	system, appendStage := initialInstructions(req, &plan, preferred, prefix.Enabled && prefix.StableInstructions, prefix.AppendStageContext)
	messages := append([]*schema.Message{schema.SystemMessage(system)}, req.Messages...)
	requiresEvidence := req.Route.RequiresEvidence()
	direct := req.AllowDirectReuse && !requiresEvidence && !HasImageContext(req.Messages)
	requireBasis := req.Route.ToolContext && !requiresEvidence
	directPrompt := initialAnswerPrompt(system, req.Route, direct, requireBasis)
	engine := plan.executor(ctx, settings, events)
	rounds := settings.MaxRounds
	if rounds <= 0 {
		rounds = maxToolRounds
	}
	var corrections correctionLedger
	rejectedSteps := make(map[[2]string]bool)

	directResult := false
	expandCalls := 0
	expandHits := 0
	// lastContent 保存正常完成的工具判断正文，供最终回答降级使用。
	lastContent := ""
	var lastInput int
	// records 跟踪每条工具结果在 messages 里的位置，供后续轮次压缩旧结果。
	var records []toolRecord
	lastRound := 0
	screening := false
	idle := 0

	for round := 0; round < rounds; round++ {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if work.Err() != nil {
			stats.Reason = "timeout"
			timedOut = true
			break
		}
		engine.Reservation = plan.reservation(records)
		// 先确定本轮实际可用的工具，再按剩余额度整理输入。
		defs := firstDefs
		decisionModel := withTools
		choice := schema.ToolChoiceAllowed
		if round > 0 {
			defs, choice = remainingTools(registry, engine, plan.current != nil)
			if len(defs) == 0 && len(plan.candidates) == 0 {
				stats.Reason = "budget_exhausted"
				break
			}
		}
		decisionCtx := work
		active := plan.current != nil
		optional := choice != schema.ToolChoiceForced
		canBind := optional && len(plan.candidates) > 0
		canPlan := optional && plan.canSubmit(engine.Options.Planner.MaxReplans)
		if !canPlan && (plan.failures >= 2 || active) && !planDisabled {
			planDisabled = true
			// Invalid plans must no longer advertise the submit_plan contract.
			system = instructions(registry)
			if active {
				system += "\n不再接受新计划，按已有任务执行，调用时仍须传 taskIds。"
			}
			appendStage = false
			stageContext(messages, records, system, plan.hint(), false)
		}
		if canPlan {
			defs = planTools(defs, active)
		} else if active || canBind {
			defs = taskTools(defs, active)
		}
		if canBind {
			defs = append(defs, bindDef())
		}
		if active {
			decisionCtx = budget.Planning(work)
		}
		stage, message := "generating", "正在生成回答"
		if screening {
			stage, message = "screening", "正在筛选相关段落"
		}
		screening = false
		if err := events.ReportProgress(ctx, stage, "", message); err != nil {
			return Result{}, err
		}
		// Definitions are immutable. Planning and binding create new schema pointers.
		if !slices.Equal(defs, firstDefs) {
			var bindErr error
			decisionModel, bindErr = withTools.WithTools(defs)
			if bindErr != nil {
				return Result{}, bindErr
			}
		}
		input := messages
		// The direct-answer contract belongs only to the first decision.
		if round == 0 && directPrompt != "" {
			input = append([]*schema.Message{schema.SystemMessage(directPrompt)}, input[1:]...)
		}
		input = fitTools(decisionCtx, input, records, round-1, metrics.ToolDecision, defs...)
		metrics.From(ctx).DecisionRound()
		decision, usage, err := modelusage.GenerateWithUsage(decisionCtx, metrics.ToolDecision, modelusage.Manage(decisionModel, budget.Admit), input, model.WithToolChoice(choice))
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if context.Cause(work) == executor.ErrWorkDeadline || errors.Is(err, modelusage.ErrRetryWindow) {
			stats.Reason = "timeout"
			timedOut = true
			break
		}
		if errors.Is(err, budget.ErrLimit) {
			stats.Reason = "budget_exhausted"
			const limitHint = "\n本轮额度不足，停止调用工具。只依据现有信息回答，说明未能确认的事项。"
			system += limitHint
			appendStage = false
			stageContext(messages, records, system, plan.hint(), false)
			break
		}
		if err != nil {
			return Result{}, err
		}
		if plan.enabled {
			log.Printf("planning request=%s round=%d offered=%t", requestID, round+1, canPlan)
		}
		modelusage.LogSettlement(requestID, "tool_round_"+strconv.Itoa(round+1), usage)
		if decision == nil {
			return Result{}, errors.New("empty decision")
		}
		calls := decision.ToolCalls
		single := len(calls) == 1
		if len(calls) == 0 {
			reuse := round == 0 && direct
			if round == 0 && requireBasis {
				return basisDecision(*decision, req.Route, modelusage.SelectedPrompt(usage)), nil
			}
			if reuse && strings.Contains(decision.Content, deferAnswer) {
				break
			}
			if modelusage.CompleteText(decision) {
				lastContent = decision.Content
				lastInput = modelusage.SelectedPrompt(usage)
				if reuse && utf8.RuneCountInString(lastContent) <= 120 &&
					!citation.ContainsMarker(lastContent) && citation.DiscardIncomplete(lastContent) == lastContent {
					return Result{AnswerInput: lastInput, Reusable: decision}, nil
				}
			}
			if engine.Used == 0 {
				log.Printf("auto chat request=%s tools=none", requestID)
			}
			break
		}
		messages = append(messages, decision)
		// 已有结果、耗尽和重复拒绝都不构成进展。新参数错误允许下一轮纠正。
		progress, satisfied := false, false
		keys := make([]failedInput, len(calls))
		requests := make([]executor.Request, len(calls))
		for i, call := range calls {
			request := &requests[i]
			*request = executor.Request{StepID: "tool-" + strconv.Itoa(round+1) + "-" + strconv.Itoa(i+1), ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments}
			keys[i] = operationInput(&plan, request.Name, request.Arguments)
			if corrections.blocked(keys[i]) {
				request.Control = &tool.Result{Status: "limit", Message: "该操作已失败，不能重复。请使用有效结果或说明缺失。"}
				continue
			}
			switch request.Name {
			case bindName:
				result := tool.Result{Status: "invalid", Message: "取得资料后单独提交证据。"}
				if canBind && single {
					result, progress = plan.bind(request.Arguments)
				}
				request.Control = &result
			case planName:
				result := toolResult{Status: "invalid", Message: "计划必须单独提交。"}
				if !canPlan {
					result.Message = "当前不能提交计划，请直接使用已提供的业务工具。"
				} else if single {
					previous := plan.current
					result = plan.submit(ctx, req, engine, request.Arguments, &rounds)
					if result.Status == "ok" && previous != nil {
						plan.retire(previous, records, messages, revoked)
					}
				} else {
					plan.failures++
					log.Printf("planning rejection=PLAN09 round=%d", round+1)
				}
				log.Printf("planning request=%s submitted=true status=%s", requestID, result.Status)
				request.Control = &result
			default:
				plan.prepare(request)
				if plan.current != nil && request.Reject != "" {
					log.Printf("planning rejection=PLAN10 round=%d tasks=%d", round+1, len(request.Tasks))
				}
			}
		}
		kind := "task_update"
		if single && requests[0].Name == planName {
			kind = "plan"
		}
		if err := plan.send(kind); err != nil {
			return Result{}, err
		}
		batch, err := engine.Run(work, registry, requests, round+1)
		timedOut = batch.TimedOut
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err != nil {
			return Result{}, err
		}
		plan.planFileRequirements()
		newEvidence := plan.observeBatch(batch) || progress
		total, gaps := plan.fileGaps()
		if len(gaps) > 0 && len(batch.Items) > 0 {
			last := &batch.Items[len(batch.Items)-1].Result
			last.Message += " 尚未核对的文件（按本轮清单顺序）：" + strings.Join(gaps, "，") + "。请绑定已有来源、补查或说明不足。"
		}
		stats.Required, stats.Confirmed = plan.coverage(total, len(gaps))
		stats.Missing = stats.Required - stats.Confirmed
		for i := range batch.Items {
			item := &batch.Items[i]
			entry, result := item.Entry, item.Result
			executed := !item.Cached && result.Attempts > 0
			if single && (progress || executed) && entry.Satisfied != nil {
				satisfied = entry.Satisfied(item.Call, result)
			}
			if entry.Verbatim {
				expandCalls++
				if plan.current == nil {
					plan.advance("", result)
				}
				if result.Status == "ok" {
					expandHits++
					countHistoryPage(ctx, item)
				}
			}
			show := item.Control == nil && !item.Cached && !item.Exhausted
			advanced := executed || item.Control != nil && item.Name == planName
			if result.Status == "invalid" {
				key := [2]string{item.Name, strings.TrimSpace(calls[i].Function.Arguments)}
				show = item.Control == nil && !rejectedSteps[key]
				advanced = advanced || show
				rejectedSteps[key] = true
			}
			progress = progress || advanced
			screening = screening || len(result.Documents) > 0
			if events.Step != nil && show {
				step := entry.ResultStep(item.Name, item.Call, result)
				step.StepID = item.StepID
				if err := events.Step(step); err != nil {
					return Result{}, err
				}
			}
			record := recordTool(item, calls[i].ID, keys[i], round, len(messages))
			records = append(records, record)
			messages = append(messages, schema.ToolMessage(record.payload, record.callID))
		}
		gapsReported := plan.reportGaps(records, messages, round)
		correctable, limited := corrections.feedback(keys, requests, records[len(records)-len(keys):], messages)
		lastRound = round
		end := completion{timeout: timedOut, limit: round+1 >= rounds, spent: engine.Spent(), progress: true}
		if plan.current == nil {
			eligible := satisfied && !gapsReported
			directResult = eligible && round == 0 && directToolResult(&batch.Items[0], req.Messages)
			if !correctable {
				end.progress = progress && (!limited || newEvidence)
				end.satisfied = eligible && end.progress
			}
		} else {
			ready, complete, err := plan.refreshTasks(engine.Allowed(true))
			if err != nil {
				return Result{}, err
			}
			if newEvidence {
				idle = 0
			} else if kind != "plan" || batch.Items[0].Result.Status != "ok" {
				idle++
			}
			stageContext(messages, records, system, plan.hint(), appendStage && !timedOut)
			switch {
			case complete:
				plan.current.Reason = "complete"
			case timedOut:
				plan.current.Reason = "timeout"
			case !ready && !correctable:
				plan.current.Reason = "blocked"
			case idle >= positive(settings.Planner.MaxNoProgressRounds, 2):
				plan.current.Reason = "no_progress"
			}
			end.planReason = plan.current.Reason
		}
		if reason := end.reason(); reason != "" {
			stats.Reason = reason
			break
		}
		if correctable {
			corrections.decisions++
		}

	}

	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if plan.current == nil && plan.failures >= 2 && !planDisabled {
		system = instructions(registry)
		appendStage = false
	}
	invalid := plan.reconcileRevocations(records, messages, revoked)
	if len(invalid) > 0 {
		lastContent = ""
		lastInput = 0
	}
	if timedOut && (plan.current == nil || plan.current.Reason != "complete") {
		system += "\n工作阶段已超时。仅使用已核实的结果，明确说明无法确认的部分，不得推测未完成查询的结果。"
		messages[0] = schema.SystemMessage(system)
		if plan.current != nil {
			plan.current.Reason = "timeout"
		}
	}
	if plan.current != nil && plan.current.Reason == "" {
		plan.current.Reason = "finalize"
	}
	if plan.current != nil || len(plan.candidates) > 0 || plan.failures >= 2 {
		stageContext(messages, records, system, plan.hint(), appendStage && !timedOut)
		if err := plan.send("task_update"); err != nil {
			return Result{}, err
		}
	}
	// 汇总一次请求里的展开情况，供后续校准 foldTurnTokens 与提示文案。
	if expandCalls > 0 {
		log.Printf("auto chat request=%s tool=expand_turn calls=%d hits=%d rounds=%d",
			requestID, expandCalls, expandHits, lastRound+1)
	}

	// 保护最后一轮证据及历史原文。
	partial := plan.partialHistory()
	if partial != "" {
		if !engine.Allowed(true) {
			partial += "本轮历史读取次数已用完。"
		} else if timedOut {
			partial += "本轮读取已超时。"
		}
		messages[0] = schema.SystemMessage(messages[0].Content + "\n" + partial + "只使用已读取的内容，禁止推断未读的原文。")
		lastContent = ""
		lastInput = 0
	}
	// Runtime builds the actual notice after seeing the tool steps. Rebuild the
	// model copy once with that suffix before admission, preserving verbatim pages.
	fitFinal := func(in []*schema.Message) []*schema.Message {
		full := append(slices.Clone(messages), in[len(messages):]...)
		return fitTools(ctx, full, records, lastRound, metrics.FinalAnswer, registry.Definitions()...)
	}
	derived := derivedBlocks(records, invalid)
	_, gaps := plan.fileGaps()
	missing := (requireBasis && len(records) == 0 && lastContent == "") || len(gaps) > 0 || !plan.fulfilled(req.Route.Intent, records)
	partialSources, pending := plan.remaining(missing)
	return Result{CanReview: !timedOut && corrections.decisions < maxCorrectionDecisions, Payloads: plan.payloads(records, invalid), PendingTasks: pending, MissingFiles: gaps, MissingEvidence: missing, PartialSources: partialSources, Derived: derived, Invalid: invalid, FitFinal: fitFinal, HistoryNotice: partial, Direct: directResult && len(records) == 1 && !timedOut, Facts: plan.store.Snapshot(), Messages: modelMessages(messages, records), LastContent: lastContent, AnswerInput: lastInput}, nil
}

func directToolResult(item *executor.Item, messages []*schema.Message) bool {
	r := item.Result
	return item.Entry.Contract.Direct != nil && !item.Cached && !item.Exhausted &&
		r.Status == "ok" && r.SourceRef == "" && r.Attempts == 1 && !r.Degraded && !HasImageContext(messages)
}

func countHistoryPage(ctx context.Context, item *executor.Item) {
	if item.Cached || item.Result.TextRange == nil {
		return
	}
	meter := metrics.From(ctx)
	meter.Count(metrics.HistoryPages, 1)
	if !item.Result.Truncated {
		meter.Count(metrics.HistoryComplete, 1)
	}
}

// HasImageContext reports attachments that must stay on the full model path.
func HasImageContext(history []*schema.Message) bool {
	for _, message := range history {
		if message != nil && (len(message.MultiContent) > 0 || strings.Contains(message.Content, "imageId=")) {
			return true
		}
	}
	return false
}

// 仅收回已完成或额度用尽的工具，其他工具仍能使用前一轮查出的信息。
func remainingTools(registry tool.Registry, engine *executor.Executor, activePlan bool) ([]*schema.ToolInfo, schema.ToolChoice) {
	protected := engine.Reservation.Ready && engine.Reservation.Protects(engine.Max-engine.Used)
	var available []*schema.ToolInfo
	for _, definition := range registry.Definitions() {
		entry, _ := registry.Lookup(definition.Name)
		if protected && (!activePlan || !entry.History) && !engine.Reservation.Includes(definition.Name) {
			continue
		}
		if engine.Allowed(entry.History) && (entry.Exhausted == nil || !entry.Exhausted()) {
			available = append(available, definition)
		}
	}
	if protected && !activePlan && len(available) > 0 {
		return available, schema.ToolChoiceForced
	}
	return available, schema.ToolChoiceAllowed
}

func derivedBlocks(records []toolRecord, invalid map[string]bool) []response.DerivedBlock {
	var derived []response.DerivedBlock
	for _, r := range records {
		if r.result.Status == "ok" && r.result.DerivedID != "" {
			// A cached execution can have several independently revocable
			// owners. invalidate already rechecked this binding and every parent.
			if r.cached {
				delete(invalid, r.result.OriginStepID)
			}
			derived = append(derived, response.DerivedBlock{Tool: r.name, Step: r.result.OriginStepID, FactID: r.result.DerivedID, Expression: r.result.Expression})
		}
	}
	return derived
}

func (plan *planning) executor(ctx context.Context, settings config.AgentConfig, events Events) *executor.Executor {
	engine := executor.New(settings)
	engine.Retry = func(ids []string) error {
		if plan.current == nil || len(ids) == 0 {
			return events.ReportProgress(ctx, "retry", "", "正在重试历史查询")
		}
		for _, id := range ids {
			if t := task.Find(plan.current, id); t != nil && t.Status == "running" {
				t.Status = "retrying"
				defer func() { t.Status = "running" }()
			}
		}
		return plan.send("retry")
	}
	engine.Returned = events.Returned
	engine.Notify = func(id, name, input, msg string) error {
		if events.StartTool != nil {
			return events.StartTool(id, name, input, msg)
		}
		return events.ReportProgress(ctx, name, input, msg)
	}
	return engine
}

func initialAnswerPrompt(system string, route tool.Routing, direct, requireBasis bool) string {
	directPrompt := ""

	if requireBasis {
		directPrompt = system + "\n需要外部观测请调用对应工具。仅解释概念、不报告任何实际观测时，topic 必须逐字选取用户问题中的概念。首轮只输出 JSON 对象 {\"mode\":\"direct\",\"basis\":\"general_knowledge\",\"topic\":\"问题中的概念\",\"answer\":\"正文\"}，假设示例改用 basis=example，不将其表述为真实查询结果。缺少依据用 {\"mode\":\"insufficient\"}。"
	} else if direct {
		directPrompt = system + "\n本次先决定是否需要工具，仍按需调用工具。无需工具时，能在120字内完整回答就直接作答。需要长答时只返回 " + deferAnswer + "，由下一步完整回答，不要压缩答案。"
	}

	if direct && route.Format.SentenceCount {
		directPrompt += "\n按指定句数直接回答，不附加句数、字数统计或自我评价。"
	}
	return directPrompt
}

// A labeled example claims no observation. Other direct answers to ambiguous
// tool hints still require review. Decode only the local copy of the message.
func basisDecision(candidate schema.Message, route tool.Routing, input int) Result {
	if !modelusage.CompleteText(&candidate) {
		return Result{MissingEvidence: true}
	}
	example, ok := decodeDirect(&candidate, route)
	if !ok && !reviewableProse(candidate.Content, route) {
		return Result{MissingEvidence: true}
	}
	return Result{AnswerInput: input, Reusable: &candidate, ReviewDirect: !ok || !example}
}

func recordTool(item *executor.Item, callID string, input failedInput, round, index int) toolRecord {
	target := item.Call.Key.Text
	if target == "" && item.Result.Status == "invalid" && item.Entry.Contract.Category == tool.Live {
		target = input.op.target
	}
	return toolRecord{
		targets: item.Call.Targets, step: item.StepID, tasks: item.Tasks, key: target, index: index, round: round,
		callID: callID, name: item.Name, cached: item.Cached, result: item.Result,
		payload: toolPayloadFor(item.Result, item.Entry.Verbatim), verbatim: item.Entry.Verbatim,
	}
}
