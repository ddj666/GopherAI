package runtime

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	modelusage "GopherAI/internal/llm"
	"context"
	"log"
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

type EventSink struct {
	Plan     func(string, *chat.Plan) error
	Progress func(stage, input, message string) error
	Step     func(chat.ToolStep) error
	Delta    func(string) error
}

type Tools struct {
	Registry           tool.Registry
	FirstTool          func(context.Context) string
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

var phoneOnly = regexp.MustCompile(`^(根据资料，|按资料，|请查资料，|资料有没有写|文档有没有写)[^，,、。！？!?；;与和及或并还另]{1,40}(电话|手机号|座机)(号码)?(是多少|是什么)?[？?]?(只按资料回答。?)?$`)

func missingPhone(question string, steps []chat.ToolStep, refs *citation.Registry) bool {
	if len(steps) == 0 || !phoneOnly.MatchString(question) || !refs.MissingPhone() {
		return false
	}
	for _, step := range steps {
		if step.Name != "search_document" || step.Status != "ok" {
			return false
		}
	}
	return true
}

// Only standalone definitions can skip tool selection. Never stream an
// undecided tool response, including when history or attachments are present.
var definition = regexp.MustCompile(`^(请)?(用一句话|简要|简单)?(解释一下|解释|介绍一下|什么是)[\p{Han}A-Za-z0-9+#. -]{1,32}[。？?]?$`)
var needsContext = regexp.MustCompile(`天气|气象|气温|预报|下雨|降雨|湿度|风速|温度|气候|空气质量|台风|降雪|预警|今天|明天|当前|实时|最新|资料|文档|文件|图片|图中|上次|之前|历史|刚才|记忆|我们|我的|这个|那个|查询|引用|搜索|查一下|顺便|并且|然后|再查|记录|对话|聊天|附件|那份|这份`)

func standaloneDefinition(req RunRequest) bool {
	return req.AllowDirectReuse && len(req.Scope.DocumentIDs) == 0 && !req.Scope.SelectedDocuments &&
		req.Scope.ExpandBefore == 0 && len(req.Messages) == 1 && req.Messages[0] != nil && req.Messages[0].Role == schema.User &&
		req.Messages[0].Content == req.Question && definition.MatchString(req.Question) && !needsContext.MatchString(req.Question)
}

func (r *Runner) Run(ctx context.Context, req RunRequest, events EventSink) (result RunResult, err error) {
	ctx = budget.Ensure(ctx, req.Scope.ExecutionID, req.Question)
	requestID := req.Scope.RequestID
	references := citation.New(req.Scope.DocumentIDs)
	if standaloneDefinition(req) {
		var directSink func(string) error
		if req.Stream {
			directSink = events.Delta
		}
		if err = (loop.Events{Progress: events.Progress}).ReportProgress(ctx, "generating", "", "正在生成回答"); err != nil {
			return result, err
		}
		messages := []*schema.Message{schema.SystemMessage("你是 GopherAI 助手。直接简明解释概念，遵守用户的篇幅要求，说明必要条件，不编造引用。"), req.Messages[0]}
		result.Content, result.Citations, err = generateModelReply(ctx, requestID, "", r.model, references, &result.PromptTokens, messages, "", directSink)
		return result, err
	}
	tools, err := r.buildTools(req, references)
	if err != nil {
		return result, err
	}

	withTools, err := r.model.WithTools(tools.Registry.Definitions())
	if err != nil {
		return result, err
	}
	defer func() {
		result.ContextDocumentIDs = references.DocumentIDs()
		if tools.CatalogDocumentIDs != nil {
			result.ContextDocumentIDs = append(result.ContextDocumentIDs, tools.CatalogDocumentIDs()...)
		}
	}()
	loopEvents := loop.Events{
		Progress: events.Progress, Plan: events.Plan,
		Step: func(step chat.ToolStep) error {
			result.Steps = append(result.Steps, step)
			if events.Step != nil {
				return events.Step(step)
			}
			return nil
		},
	}
	decision, err := loop.Run(ctx, withTools, loop.Request{
		Resolve: references.Resolve, DocumentIDs: req.Scope.DocumentIDs, ExecutionID: req.Scope.ExecutionID, Question: req.Question, RequestID: requestID, Messages: req.Messages, Registry: tools.Registry, FirstTool: tools.FirstTool,
		AllowDirectReuse: req.AllowDirectReuse, Stream: req.Stream,
	}, loopEvents)
	if err != nil {
		return result, err
	}
	if decision.Reusable != nil {
		result.PromptTokens = modelusage.PromptTokensOf(decision.Reusable)
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if req.Stream && events.Delta != nil {
			if err := events.Delta(decision.Reusable.Content); err != nil {
				return result, err
			}
		}
		result.Content = decision.Reusable.Content
		log.Printf("auto chat request=%s final=reused_decision", requestID)
		return result, nil
	}
	message := "正在生成回答"
	if len(references.DocumentIDs()) > 0 {
		message = "正在整理回答"
	}
	if err := loopEvents.ReportProgress(ctx, "generating", "", message); err != nil {
		return result, err
	}
	var stream func(string) error
	if req.Stream {
		stream = events.Delta
		if stream == nil {
			stream = func(string) error { return nil }
		}
	}
	if missingPhone(req.Question, result.Steps, references) {
		result.Content = "本轮资料未找到所问的电话号码，无法确认。"
		if stream != nil {
			err = stream(result.Content)
		}
		return result, err
	}
	if checked := checkedDocumentReply(req.Question, decision.Facts, result.Steps); checked != "" {
		result.Content = checked
		result.Citations = references.Sources(checked)
		if stream != nil {
			err = stream(checked)
		}
		return result, err
	}
	result.Content, result.Citations, err = generateFinalReply(ctx, requestID, withTools, references,
		&result.PromptTokens, decision.Messages, decision.LastContent, stream, result.Steps, scheduleAnswer(req.Question, decision.Facts, req.Scope.DocumentIDs))
	return result, err
}
