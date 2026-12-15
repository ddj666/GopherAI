package runtime

import (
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
	return &Runner{model: llm, buildTools: buildTools}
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

func (r *Runner) Run(ctx context.Context, req RunRequest, events EventSink) (result RunResult, err error) {
	requestID := req.Scope.RequestID
	references := citation.New(req.Scope.DocumentIDs)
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
		Progress: events.Progress,
		Step: func(step chat.ToolStep) error {
			result.Steps = append(result.Steps, step)
			if events.Step != nil {
				return events.Step(step)
			}
			return nil
		},
	}
	decision, err := loop.Run(ctx, withTools, loop.Request{
		RequestID: requestID, Messages: req.Messages, Registry: tools.Registry, FirstTool: tools.FirstTool,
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
	if err := loopEvents.ReportProgress(ctx, "generating", "", "正在生成回答"); err != nil {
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
	result.Content, result.Citations, err = generateFinalReply(ctx, requestID, withTools, references,
		&result.PromptTokens, decision.Messages, decision.LastContent, stream, result.Steps)
	return result, err
}
