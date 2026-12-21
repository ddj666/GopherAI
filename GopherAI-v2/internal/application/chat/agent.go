package chat

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	agentmemory "GopherAI/internal/agent/memory"
	"GopherAI/internal/agent/prompt"
	agentruntime "GopherAI/internal/agent/runtime"
	"GopherAI/internal/agent/tool"
	mysqlstore "GopherAI/internal/data/mysql"
	documenttool "GopherAI/internal/tools/document"
	historytool "GopherAI/internal/tools/history"
	imagetool "GopherAI/internal/tools/image"
	weathertool "GopherAI/internal/tools/weather"
	"GopherAI/model"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
)

type agentHistoryTools struct {
	expand   func(context.Context, uint) (string, error)
	search   historytool.Lookup
	describe func(context.Context, string) (string, error)
}

func (service *Service) runAgent(ctx context.Context, req agentruntime.RunRequest, events agentruntime.EventSink, history agentHistoryTools) (agentruntime.RunResult, error) {
	chatModel, err := service.models.NewChatModel(ctx)
	if err != nil {
		return agentruntime.RunResult{}, err
	}
	runner := agentruntime.New(chatModel, func(req agentruntime.RunRequest, references *citation.Registry) (agentruntime.Tools, error) {
		scope := req.Scope
		documents := documenttool.NewSearch(service.documents.ForTurn(), references.Add, scope.DocumentOwner, scope.SelectedDocuments, scope.DocumentIDs)
		weather := weathertool.New(scope.RequestID, service.weather, func(city, source string) tool.Result {
			return weathertool.VerifySource(city, source, req.Question, req.Messages, references.Resolve(source))
		}, references.RecordWeather)
		weather.Satisfied = weathertool.WeatherOnly(req.Question)
		docFirst := documents.Prefer(ctx, req.Question)
		if docFirst && !weathertool.Requested(req.Question) {
			weather.Unavailable = "本轮只要求核对资料，未要求查询实时天气。"
		}
		registry, err := tool.NewRegistry(
			documents.Entry(req.Question), weather,
			historytool.Expand(scope.RequestID, history.expand),
			historytool.Search(scope.RequestID, history.search),
			imagetool.New(scope.RequestID, history.describe),
		)
		if err != nil {
			return agentruntime.Tools{}, err
		}
		return agentruntime.Tools{
			Registry: registry, CatalogDocumentIDs: documents.CatalogDocumentIDs,
			FirstTool: func(ctx context.Context) string {
				if docFirst {
					return documenttool.Name
				}
				return ""
			},
		}, nil
	})
	return runner.Run(ctx, req, events)
}

func explicitHistorySearch(question string) bool {
	q := strings.ToLower(question)
	for _, term := range []string{"搜索", "检索", "查找", "查历史", "查一下历史", "翻找", "翻一下", "search", "look up"} {
		if strings.Contains(q, term) {
			return true
		}
	}
	return false
}

func (service *Service) generateTurn(ctx context.Context, req AutoRequest, question model.Message, prepared PreparedTurn, turn *model.ChatTurn, events agentruntime.EventSink) (string, error) {
	ctx = budget.Start(ctx, req.ExecutionID, question.Content)
	documents := prepared.Documents
	contextResult, err := service.context.Build(ctx, prompt.Input{
		NewSession: prepared.NewSession,
		RequestID:  req.RequestID, UserName: turn.UserName, Question: question, DocumentIDs: documents.IDs, Retry: req.Retry,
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
	if scope.ExpandBefore > 0 || slices.ContainsFunc(contextResult.Messages, func(m *schema.Message) bool { return strings.Contains(m.Content, "imageId=") }) {
		tools.describe = func(describeCtx context.Context, imageID string) (string, error) {
			return service.images.Describe(describeCtx, scope, imageID)
		}
	}
	if scope.ExpandBefore > 0 {
		tools.expand = func(expandCtx context.Context, turnID uint) (string, error) {
			text, ids, err := service.context.Expand(expandCtx, scope, turnID)
			dependencies.Lock()
			historyDocuments = append(historyDocuments, ids...)
			dependencies.Unlock()
			return text, err
		}
	}
	if scope.ExpandBefore > 0 && (!contextResult.EarlierInFull || explicitHistorySearch(question.Content)) {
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
			SelectedDocuments: documents.Mode == mysqlstore.SelectedDocuments, ExpandBefore: scope.ExpandBefore,
		},
		Question: question.Content, Messages: contextResult.Messages, Stream: events.Delta != nil,
		AllowDirectReuse: question.ImageID == "" && len(historyDocuments) == 0,
	}, events, tools)
	turn.Citations, turn.PromptTokens = answer.Citations, answer.PromptTokens
	contextIDs := append(historyDocuments, answer.ContextDocumentIDs...)
	slices.Sort(contextIDs)
	turn.ContextDocumentIDs = slices.Compact(contextIDs)
	turn.TrackedDocuments = true
	return answer.Content, err
}
