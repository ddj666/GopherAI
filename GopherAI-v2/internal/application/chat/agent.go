package chat

import (
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	agenthistory "GopherAI/internal/agent/history"
	agentmemory "GopherAI/internal/agent/memory"
	"GopherAI/internal/agent/prompt"
	agentruntime "GopherAI/internal/agent/runtime"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/directive"
	"GopherAI/internal/domain/document"
	"GopherAI/internal/domain/location"
	"GopherAI/internal/tools/calculator"
	documenttool "GopherAI/internal/tools/document"
	historytool "GopherAI/internal/tools/history"
	imagetool "GopherAI/internal/tools/image"
	weathertool "GopherAI/internal/tools/weather"
	weatherintent "GopherAI/internal/tools/weather/intent"
	"GopherAI/model"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
)

var routes = tool.NewRouter(weatherintent.Policy(),
	directive.Policy{Name: calculator.Name, Hints: []string{"计算器"}},
	directive.Policy{Name: documenttool.Name}, directive.Policy{Name: historytool.SearchName},
	directive.Policy{Name: historytool.ExpandName}, directive.Policy{Name: imagetool.Name})

type agentHistoryTools struct {
	expand   func(context.Context, agenthistory.TurnRef) (agenthistory.Expanded, error)
	search   historytool.Lookup
	describe func(context.Context, string) (string, error)
}

func (service *Service) runAgent(ctx context.Context, req agentruntime.RunRequest, events agentruntime.EventSink, history agentHistoryTools, intent tool.Routing) (agentruntime.RunResult, error) {
	req.Route = intent
	chatModel, err := service.models.NewChatModel(ctx)
	if err != nil {
		return agentruntime.RunResult{}, err
	}
	runner := agentruntime.New(chatModel, service.turnTools(ctx, history))
	return runner.Run(ctx, req, events)
}

// Build from the authorized turn. A current image is already in the model
// input. An upload alone neither requires a search nor grants access.
func (service *Service) turnTools(ctx context.Context, history agentHistoryTools) agentruntime.BuildTools {
	return func(req agentruntime.RunRequest, references *citation.Registry) (agentruntime.Tools, error) {
		intent := req.Route
		scope := req.Scope
		reader := service.documents.ForTurn()
		reader.LocalOnly = intent.ExternalBan
		documents := documenttool.NewSearch(reader, references.Add, scope.DocumentOwner, scope.SelectedDocuments, scope.DocumentIDs)
		weather := weathertool.NewBound(scope.RequestID, req.Question, req.Messages, req.Evidence, service.weather, references.BindMatch(location.CityInText))
		weather.Satisfied = weathertool.WeatherOnly(req.Question, config.AgentSettings().WeatherDirectReplyEnabled)

		requireDoc, docFirst := documents.SourcePolicy(ctx, intent)
		calc := calculator.ForTurn(req.Question, req.Evidence, len(scope.DocumentIDs) > 0)
		registry, err := intent.Registry(calc, documents.EntryFor(req.Question, intent), weather,
			historytool.Expand(scope.RequestID, history.expand),
			historytool.Search(scope.RequestID, history.search),
			imagetool.New(scope.RequestID, history.describe),
		)
		if err != nil {
			return agentruntime.Tools{}, err
		}
		return agentruntime.Tools{
			Registry: registry, CatalogDocumentIDs: documents.CatalogDocumentIDs,
			RequireDocument: requireDoc,
			FirstTool: func(ctx context.Context) string {
				if docFirst {
					return documenttool.Name
				}
				return registry.Preferred(intent.Intent)

			},
		}, nil
	}
}

func (service *Service) generateTurn(ctx context.Context, req AutoRequest, question model.Message, prepared PreparedTurn, turn *model.ChatTurn, events agentruntime.EventSink) (string, error) {
	ctx = budget.Start(ctx, req.ExecutionID, question.Content)
	documents := prepared.Documents
	intent := routes.Parse(question.Content)
	if intent.Context.ExcludeDocumentEvidence {
		documents.IDs = nil
	}
	contextResult, err := service.context.Build(ctx, prompt.Input{
		NoHistoryLookup: intent.History == tool.Forbidden || intent.Tools[historytool.SearchName] == tool.Forbidden, Policy: intent.Context, NewSession: prepared.NewSession,
		RequestID: req.RequestID, UserName: turn.UserName, Question: question, DocumentIDs: documents.IDs, Retry: req.Retry,
		MemorySnapshot: turn.MemorySnapshot, MemorySnapshotVersion: turn.MemorySnapshotVersion,
	})
	if err != nil {
		return "", err
	}
	// 快照必须在模型调用前写入：首轮失败或停止后重新生成仍能还原当时的记忆。
	// 已保存的快照不会被普通重新生成覆盖，只有尚未建立的问答才在这里补建。
	persist := !req.Retry || turn.MemorySnapshotVersion == agentmemory.SnapshotPending
	selection, err := service.prepareMemory(ctx, turn, contextResult.Memory, persist)
	if err != nil {
		return "", err
	}
	if len(selection.Items) != len(contextResult.Memory.Items) {
		contextResult.ApplyMemory(selection)
	}
	var dependencies sync.Mutex
	historyDocuments, scope := contextResult.DocumentIDs, contextResult.Scope
	var tools agentHistoryTools
	// 可展开的旧轮次也可能返回图片编号。
	if intent.History != tool.Forbidden && (scope.ExpandBefore > 0 || slices.ContainsFunc(contextResult.Messages, func(m *schema.Message) bool { return strings.Contains(m.Content, "imageId=") })) {
		tools.describe = func(describeCtx context.Context, imageID string) (string, error) {
			return service.images.DescribeForTurn(describeCtx, scope, imageID, !intent.ExternalBan)
		}
	}
	if intent.History != tool.Forbidden && scope.ExpandBefore > 0 {
		reader := agenthistory.NewReader(scope, service.context.Expand)
		tools.expand = func(expandCtx context.Context, ref agenthistory.TurnRef) (agenthistory.Expanded, error) {
			text, ids, err := reader.Read(expandCtx, ref)
			dependencies.Lock()
			historyDocuments = append(historyDocuments, ids...)
			dependencies.Unlock()
			return text, err
		}
	}
	if intent.History != tool.Forbidden && scope.ExpandBefore > 0 && (!contextResult.EarlierInFull || intent.History == tool.Required) {
		tools.search = func(searchCtx context.Context, query string, limit int) ([]tool.HistoryMatch, error) {
			matches, ids, err := service.context.SearchEarlier(searchCtx, scope, query, limit)
			dependencies.Lock()
			historyDocuments = append(historyDocuments, ids...)
			dependencies.Unlock()
			return matches, err
		}
	}
	answer, err := service.runAgent(ctx, agentruntime.RunRequest{
		Scope: agentruntime.RunScope{
			UserName: turn.UserName, SessionID: turn.SessionID, RequestID: req.RequestID, ExecutionID: req.ExecutionID,
			QuestionID: question.ID, DocumentOwner: documents.Owner, DocumentIDs: documents.IDs,
			SelectedDocuments: documents.Mode == document.SelectedMode, ExpandBefore: scope.ExpandBefore,
		},
		Question: question.Content, Messages: contextResult.Messages, Stream: events.Delta != nil,
		AllowDirectReuse: question.ImageID == "" && len(historyDocuments) == 0,
	}, events, tools, intent)
	turn.Citations, turn.PromptTokens = answer.Citations, answer.PromptTokens
	contextIDs := append(historyDocuments, answer.ContextDocumentIDs...)
	slices.Sort(contextIDs)
	turn.ContextDocumentIDs = slices.Compact(contextIDs)
	turn.TrackedDocuments = true
	return answer.Content, err
}
