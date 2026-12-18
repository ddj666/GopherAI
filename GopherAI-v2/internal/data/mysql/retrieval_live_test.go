package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/citation"
	agent "GopherAI/internal/agent/runtime"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/application/document"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/retrieval"
	"GopherAI/internal/llm/deepseek"
	docs "GopherAI/internal/tools/document"
	"context"
	"github.com/cloudwego/eino/schema"
	"testing"
	"time"
)

// Only run on the synthetic leave policy inserted by TestVectorLifecycle.
// Time the first visible delta including tool selection, retrieval and generation.
func measureRetrieval(t *testing.T, repo *Documents, owner int64, id uint, base rag.Retriever) {
	t.Helper()
	ids := []uint{id}
	for _, mode := range []string{"ordinary", "lexical", "hybrid", "hybrid-ranked"} {
		r := base
		r.Rerank = mode == "hybrid-ranked"
		r.Cache = rag.NewQueryCache(retrieval.Spec{Version: "fixture", Model: "flash", Dimension: 1024})
		service := document.NewHybridService(repo, r)
		question := "根据资料，工作一年能申请几天年假？"
		if mode == "lexical" {
			service = document.NewService(repo)
		}
		if mode == "ordinary" {
			question = "用一句话解释计算机缓存。"
			r.Model = unavailableQuery{}
			service = document.NewHybridService(repo, r)
		}
		for i := 0; i < 3; i++ {
			ctx, stop := context.WithTimeout(t.Context(), 40*time.Second)
			llm, err := deepseek.NewChatModel(ctx)
			if err != nil {
				stop()
				t.Fatal("model initialization failed")
			}
			runner := agent.New(llm, func(req agent.RunRequest, refs *citation.Registry) (agent.Tools, error) {
				search := docs.NewSearch(service.ForTurn(), refs.Add, owner, true, ids)
				registry, err := tool.NewRegistry(search.Entry(question))
				tools := agent.Tools{Registry: registry, CatalogDocumentIDs: search.CatalogDocumentIDs}
				if mode != "ordinary" {
					tools.FirstTool = func(context.Context) string { return docs.Name }
				}
				return tools, err
			})
			started := time.Now()
			var values map[string]any
			ctx, meter := metrics.Start(metrics.ObserveChat(ctx, func(v map[string]any) { values = v }), started, "fixture", true)
			var first time.Duration
			result, err := runner.Run(ctx, agent.RunRequest{Scope: agent.RunScope{RequestID: "fixture", DocumentOwner: owner, DocumentIDs: ids}, Question: question, Messages: []*schema.Message{schema.UserMessage(question)}, Stream: true, AllowDirectReuse: true}, agent.EventSink{Delta: func(text string) error {
				if first == 0 && text != "" {
					first = time.Since(started)
				}
				return nil
			}})
			stop()
			meter.Log("sample")
			if err != nil || first == 0 || result.Content == "" {
				t.Fatal("stream failed", mode)
			}
			searches, _ := values["rag_searches"].([]metrics.Retrieval)
			if mode == "ordinary" && len(searches) > 0 || mode != "ordinary" && (len(searches) == 0 || len(result.Citations) == 0 || searches[0].Degraded) {
				t.Fatal("unexpected retrieval", mode, searches)
			}
			t.Log("sample", mode, i, "first_ms", first.Milliseconds(), "model_calls", values["model_calls"], "searches", len(searches))
		}
	}
}

type unavailableQuery struct{}

func (unavailableQuery) EmbedQuery(context.Context, string) ([]float32, error) {
	return nil, context.DeadlineExceeded
}
