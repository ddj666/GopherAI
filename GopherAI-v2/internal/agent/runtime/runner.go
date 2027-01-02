package runtime

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	modelusage "GopherAI/internal/llm"
	"context"
	"errors"

	"GopherAI/internal/agent/response"
	"regexp"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type RunScope struct {
	UserName          string
	SessionID         string
	RequestID         string
	ExecutionID       string
	QuestionID        uint
	DocumentOwner     int64
	DocumentIDs       []uint
	SelectedDocuments bool
	ExpandBefore      uint
}

type RunRequest struct {
	Evidence         *evidence.Store
	Route            tool.Routing
	Scope            RunScope
	Question         string
	Messages         []*schema.Message
	Stream           bool
	AllowDirectReuse bool
}

type RunResult struct {
	Content            string
	Citations          []chat.Citation
	Steps              []chat.ToolStep
	ContextDocumentIDs []uint
	PromptTokens       int
}

// ErrPhaseWrite marks only a failed notification transport. State updates,
// cancellation, start, tool and body writes retain their original errors.
var ErrPhaseWrite = errors.New("phase notification delivery failed")

type phaseKey struct{}
type reportPhase func(string, string) error

func phase(ctx context.Context, name, message string) error {
	if report, _ := ctx.Value(phaseKey{}).(reportPhase); report != nil {
		return report(name, message)
	}
	return nil
}

// Only the synchronous final pass can detach after a notification failure.
// Never start another inference or emit a frame to the damaged stream.
func withFinalPhases(ctx context.Context, events *EventSink) context.Context {
	report, send := events.Phase, events.Delta
	lost := false
	if send != nil {
		events.Delta = func(text string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if lost {
				return nil
			}
			return send(text)
		}
	}
	return context.WithValue(ctx, phaseKey{}, reportPhase(func(name, message string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if lost {
			return ErrPhaseWrite
		}
		err := report(name, message)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, ErrPhaseWrite) {
			return err
		}
		lost = true
		if name == "verifying" {
			return nil
		}
		return err
	}))
}

type EventSink struct {
	Phase     reportPhase
	Returned  func(string) error
	StartTool func(id, name, input, message string) error
	Plan      func(string, *chat.Plan) error
	Progress  func(stage, input, message string) error
	Step      func(chat.ToolStep) error
	Reconcile func(string, []Revocation) error
	Delta     func(string) error
}

type Tools struct {
	Registry  tool.Registry
	FirstTool func(context.Context) string

	RequireDocument    bool
	CatalogDocumentIDs func() []uint
}

type BuildTools func(RunRequest, *citation.Registry) (Tools, error)

type Runner struct {
	model      model.ToolCallingChatModel
	buildTools BuildTools
}

func New(llm model.ToolCallingChatModel, buildTools BuildTools) *Runner {
	return &Runner{model: modelusage.Manage(llm, budget.Admit), buildTools: buildTools}
}

// Only standalone definitions can skip tool selection. Never stream an
// undecided tool response, including when history or attachments are present.
var definition = regexp.MustCompile(`^(请)?(用一句话|简要|简单)?(解释一下|解释|介绍一下|什么是)[\p{Han}A-Za-z0-9+#. -]{1,32}[。？?]?$`)
var needsContext = regexp.MustCompile(`今天|明天|当前|实时|最新|资料|文档|文件|图片|图中|上次|之前|历史|刚才|记忆|我们|我的|这个|那个|查询|引用|搜索|查一下|顺便|并且|然后|再查|记录|对话|聊天|附件|那份|这份`)

func standaloneDefinition(req RunRequest) bool {
	return req.AllowDirectReuse && len(req.Scope.DocumentIDs) == 0 && !req.Scope.SelectedDocuments &&
		req.Scope.ExpandBefore == 0 && len(req.Messages) == 1 && req.Messages[0] != nil && req.Messages[0].Role == schema.User &&
		req.Messages[0].Content == req.Question && !req.Route.ToolContext && !req.Route.RequiresEvidence() &&
		!loop.HasImageContext(req.Messages) && definition.MatchString(req.Question) && !needsContext.MatchString(req.Question)
}

func (r *Runner) Run(ctx context.Context, req RunRequest, events EventSink) (result RunResult, err error) {
	defer func() { result.PromptTokens = max(0, result.PromptTokens) }()
	if events.Phase != nil {
		ctx = withFinalPhases(ctx, &events)
	}
	req.Route = req.Route.OrParse(req.Question)
	if req.Route.NeedsFileCoverage(len(req.Scope.DocumentIDs)) {
		req.Route.Document = tool.Required
	}
	ctx = budget.Ensure(ctx, req.Scope.ExecutionID, req.Question)
	ctx = modelusage.WithPrefixTrace(ctx, budget.Estimate)
	requestID := req.Scope.RequestID
	references := citation.New(req.Scope.DocumentIDs)
	req.Evidence = evidence.New(req.Scope.DocumentIDs, references.Resolve)
	var send func(string) error
	if req.Stream {
		send = events.Delta
	}
	direct := func(messages []*schema.Message) (RunResult, error) {
		if err = (loop.Events{Progress: events.Progress}).ReportProgress(ctx, "generating", "", "正在生成回答"); err != nil {
			return result, err
		}
		result.Content, err = replyWithPages(ctx, req.Route, requestID, "", r.model, references, &result.PromptTokens, messages, "", send, nil)
		return result, err
	}
	if standaloneDefinition(req) {
		messages := []*schema.Message{schema.SystemMessage("你是 GopherAI 助手。直接简明解释概念，遵守用户的篇幅要求，说明必要条件，不编造引用。"), req.Messages[0]}
		return direct(messages)
	}
	tools, err := r.buildTools(req, references)
	if err != nil {
		return result, err
	}

	if tools.RequireDocument && req.Route.Document != tool.Forbidden {
		req.Route.Document = tool.Required
	}
	// A missing prerequisite must never escape through reuse, a direct tool or a stream.
	missing := func() (RunResult, error) {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		text := "本轮没有取得所需的查询结果，无法核实。"
		if req.Route.Document == tool.Required {
			text = "本轮没有取得指定资料的原文，无法核实。"
		}
		result.Content, result.Citations, err = response.Deliver(ctx, references, text, send)
		return result, err
	}
	// EINO rejects binding an empty tool list. When every tool is excluded,
	// use the unbound managed model and preserve the existing conversation.
	defs := tools.Registry.Definitions()
	withTools := r.model
	if len(defs) == 0 {
		if req.Route.RequiresEvidence() {
			return missing()
		}
		if !req.Route.ToolContext {
			messages := append([]*schema.Message{schema.SystemMessage("遵守本轮查询限制，仅依据已有上下文回答。缺少信息时说明限制，不虚构资料或实时观测。")}, req.Messages...)
			return direct(messages)
		}
	} else {
		withTools, err = r.model.WithTools(defs)
		if err != nil {
			return result, err
		}
	}
	defer func() {
		result.ContextDocumentIDs = references.DocumentIDs()
		if tools.CatalogDocumentIDs != nil {
			result.ContextDocumentIDs = append(result.ContextDocumentIDs, tools.CatalogDocumentIDs()...)
		}
	}()
	loopEvents := loop.Events{
		Returned: events.Returned, StartTool: events.StartTool, Progress: events.Progress, Plan: events.Plan,
		Step: func(step chat.ToolStep) error {
			result.Steps = append(result.Steps, step)
			if events.Step != nil {
				return events.Step(step)
			}
			return nil
		},
	}
	if events.Phase != nil {
		loopEvents.Progress = func(stage, input, msg string) error {
			if stage == "generating" {
				return events.Phase("deciding", "正在分析请求")
			}
			if events.Progress != nil {
				return events.Progress(stage, input, msg)
			}
			return nil
		}
	}
	decision, err := loop.Run(ctx, withTools, loop.Request{Evidence: req.Evidence,
		Route: req.Route, Resolve: references.Resolve, DocumentIDs: req.Scope.DocumentIDs, ExecutionID: req.Scope.ExecutionID, Question: req.Question, RequestID: requestID, Messages: req.Messages, Registry: tools.Registry, FirstTool: tools.FirstTool,
		AllowDirectReuse: req.AllowDirectReuse, Stream: req.Stream,
	}, loopEvents)
	if err != nil {
		return result, err
	}
	if decision.Reusable != nil {
		if req.Route.RequiresEvidence() {
			return missing()
		}
		candidateReady(ctx)
		var reviewOnly int
		selected := decision.AnswerInput
		if decision.ReviewDirect {
			review, reviewErr := reviewSelection(ctx, r.model, requestID, req.Question, nil, []string{decision.Reusable.Content})
			if reviewErr != nil {
				return result, reviewErr
			}
			selected = review.settle(selected, false)
			if review.valid {
				reviewOnly = modelusage.SelectedPrompt(review.usage)
			}
			if !review.valid || len(review.ids) != 1 {
				result.PromptTokens = selected
				return missing()
			}
		}
		result.PromptTokens = selected
		if err := ctx.Err(); err != nil {
			return result, err
		}
		p := response.New(ctx, references, send)
		p.CheckHistory(expandedPages(tools.Registry, decision.Payloads))
		if err = p.Push(decision.Reusable.Content); err == nil {
			result.Content, result.Citations, err = p.Finish()
			if p.OnlyReplacements() {
				result.PromptTokens = reviewOnly
			}
			if err == nil && !modelusage.HasVisibleContent(result.Content) {
				result.PromptTokens = reviewOnly
				return missing()
			}
		}
		return result, err
	}
	changes := revokeSteps(result.Steps, decision.Invalid)
	if len(changes) > 0 {
		references.RetainBindings(func(input, ref string) bool {
			for _, s := range result.Steps {
				if s.Status == "ok" && s.Input == input && s.SourceRef == ref {
					return true
				}
			}
			return false
		})
		if events.Reconcile != nil {
			if err := events.Reconcile(req.Scope.ExecutionID, changes); err != nil {
				return result, err
			}
		}
	}
	if decision.MissingEvidence && len(result.Steps) == 0 && len(decision.PendingTasks) == 0 {
		return missing()
	}
	message := "正在生成回答"
	if references.HasDocuments() {
		message = "正在整理回答"
	}
	if err := (loop.Events{Progress: events.Progress}).ReportProgress(ctx, "generating", "", message); err != nil {
		return result, err
	}
	if req.Stream && send == nil {
		send = func(string) error { return nil }
	}
	result.Content, result.Citations, err = deliverDecision(ctx, req, tools.Registry, decision, withTools, references, &result.PromptTokens, send, result.Steps)
	return result, err
}

type Revocation struct {
	Index                          int
	StepID, Name, Input, SourceRef string
}

func (v Revocation) Apply(s *chat.ToolStep) {
	s.Outcome = ""
	s.Status, s.Output, s.ErrorCode, s.SourceRef = "failed", "前置证据已失效。", "out_of_scope", ""
}

func revokeSteps(steps []chat.ToolStep, invalid map[string]bool) []Revocation {
	var changes []Revocation
	for i, step := range steps {
		if !invalid[step.StepID] || step.Status != "ok" {
			continue
		}
		change := Revocation{Index: i, Name: step.Name, Input: step.Input, StepID: step.StepID, SourceRef: step.SourceRef}
		change.Apply(&steps[i])
		changes = append(changes, change)
	}
	return changes
}
