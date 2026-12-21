package metrics

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"sync"
	"time"
)

type Stage int

const (
	History Stage = iota
	Context
	Decision
	Document
	MCP
	Generation
	Save
	stageCount
)

var stageNames = [...]string{"history_ms", "context_ms", "decision_ms", "document_ms", "mcp_ms", "generation_ms", "save_ms"}

type requestKey struct{}
type observerKey struct{}

// ObserveChat attaches an optional receiver for the chat request's final metrics.
func ObserveChat(ctx context.Context, observe func(map[string]any)) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

type Chat struct {
	logical, retries, rejected, canceled                          int
	queue                                                         time.Duration
	retrievals                                                    []Retrieval
	usage                                                         [modelStageCount]stageUsage
	observe                                                       func(map[string]any)
	mu                                                            sync.Mutex
	started                                                       time.Time
	firstText, firstDecision, finalFirstText                      *int64
	times                                                         [stageCount]time.Duration
	requestID                                                     string
	stream                                                        bool
	toolRetries, compressions, trimmedTokens                      int
	modelCalls, toolCalls, summaryCalls, fallbackCount            int
	decisionRounds, ragSections                                   int
	missingUsage, missingCache                                    int
	input, output, hit, miss, cacheInput                          int64
	dbQueries                                                     int
	documentCacheHits, documentSectionLoads, documentContentReads int
	dbTime                                                        time.Duration
	dbGroups                                                      [dbGroupCount]databaseStats
	summaryModelTime                                              time.Duration
}

func Start(ctx context.Context, started time.Time, requestID string, stream bool) (context.Context, *Chat) {
	observe, _ := ctx.Value(observerKey{}).(func(map[string]any))
	m := &Chat{started: started, requestID: requestID, stream: stream, observe: observe}
	return context.WithValue(ctx, requestKey{}, m), m
}

func From(ctx context.Context) *Chat {
	m, _ := ctx.Value(requestKey{}).(*Chat)
	return m
}

func (m *Chat) Track(stage Stage) func() {
	if m == nil {
		return func() {}
	}
	started := time.Now()
	return func() { m.mu.Lock(); defer m.mu.Unlock(); m.times[stage] += time.Since(started) }
}

func (m *Chat) Tool() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.toolCalls++
}

func (m *Chat) DecisionRound() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.decisionRounds++
}

func (m *Chat) RAGSections(count int) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ragSections += count
}

func (m *Chat) DocumentReads(cacheHits, sectionLoads, contentReads int) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.documentCacheHits += cacheHits
	m.documentSectionLoads += sectionLoads
	m.documentContentReads += contentReads
}

// FinalFirstText 仅记录独立生成调用返回首段正文的等待时间。
func (m *Chat) FinalFirstText(start time.Time) {
	if m == nil {
		return
	}
	elapsed := time.Since(start).Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.finalFirstText == nil {
		m.finalFirstText = &elapsed
	}
}

func (m *Chat) FirstText() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.firstText == nil {
		elapsed := time.Since(m.started).Milliseconds()
		m.firstText = &elapsed
	}
}

func (m *Chat) Log(status string) {
	m.log("chat_metrics", status)
}

func (m *Chat) LogSummary(status string) {
	m.log("summary_metrics", status)
}

func (m *Chat) log(event, status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	values := map[string]any{
		"request_id": m.requestID, "status": status, "total_ms": time.Since(m.started).Milliseconds(),
		"logical_calls": m.logical, "queue_ms": m.queue.Milliseconds(), "model_retries": m.retries, "model_rejected": m.rejected, "model_cancelled": m.canceled, "model_calls": m.modelCalls, "summary_calls": m.summaryCalls,
		"usage_missing_calls": m.missingUsage, "cache_usage_missing_calls": m.missingCache,
		"db_queries": m.dbQueries, "db_ms": m.dbTime.Milliseconds(),
		"input_tokens": nil, "output_tokens": nil, "cache_hit_tokens": nil, "cache_miss_tokens": nil, "cache_hit_rate": nil, "cache_observed_input_tokens": nil,
	}
	if event == "summary_metrics" {
		values["model_ms"] = m.summaryModelTime.Milliseconds()
	} else {
		values["first_decision_ms"], values["final_first_text_ms"] = m.firstDecision, m.finalFirstText
		values["stream"], values["first_text_ms"] = m.stream, m.firstText
		values["tool_calls"], values["fallback_count"] = m.toolCalls, m.fallbackCount
		values["decision_rounds"], values["rag_sections"] = m.decisionRounds, m.ragSections
		if len(m.retrievals) > 0 {
			values["rag_searches"] = m.retrievals
		}
		values["document_cache_hits"] = m.documentCacheHits
		values["document_section_loads"] = m.documentSectionLoads
		values["document_content_reads"] = m.documentContentReads
		for stage, name := range stageNames {
			values[name] = m.times[stage].Milliseconds()
		}
	}
	groups := make(map[string]map[string]int64)
	for group, stats := range m.dbGroups {
		if stats.queries > 0 {
			groups[dbGroupNames[group]] = map[string]int64{"queries": int64(stats.queries), "ms": stats.elapsed.Milliseconds()}
		}
	}
	values["model_groups"] = m.modelGroups()
	values["db_groups"] = groups
	if m.modelCalls > 0 && m.missingUsage == 0 {
		values["input_tokens"], values["output_tokens"] = m.input, m.output
	}
	if m.modelCalls > 0 && m.missingCache == 0 {
		values["cache_hit_tokens"], values["cache_miss_tokens"] = m.hit, m.miss
	}
	if m.cacheInput > 0 {
		values["cache_hit_rate"] = float64(m.hit) / float64(m.cacheInput)
		values["cache_observed_input_tokens"] = m.cacheInput
	}
	attrs := make([]slog.Attr, 0, len(values))
	for key, value := range values {
		attrs = append(attrs, slog.Any(key, value))
	}
	chatLogger.LogAttrs(context.Background(), slog.LevelInfo, event, attrs...)
	if m.observe != nil && event == "chat_metrics" {
		m.observe(values)
	}
}

var chatLogger = slog.New(slog.NewJSONHandler(os.Stderr, nil))

func (m *Chat) Gateway(event string, elapsed time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queue += elapsed
	switch event {
	case "logical":
		m.logical++
	case "retry":
		m.retries++
	case "reject":
		m.rejected++
	case "cancel":
		m.canceled++
	}
}

func (m *Chat) Execution(id, status, reason string, completed, replans int) *string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	data := map[string]any{"schemaVersion": 1, "executionId": id, "status": status, "logicalCalls": m.logical, "modelCalls": m.modelCalls, "toolCalls": m.toolCalls, "toolRetries": m.toolRetries, "compressions": m.compressions, "trimmedTokens": m.trimmedTokens, "modelRetries": m.retries, "queueMs": m.queue.Milliseconds(), "firstTextMs": m.firstText, "missingUsage": m.missingUsage, "completedTasks": completed, "replans": replans, "rounds": m.decisionRounds}
	data["reason"] = reason
	data["toolLogicalCalls"] = m.toolCalls - m.toolRetries
	if m.missingUsage == 0 {
		data["inputTokens"] = m.input
		data["outputTokens"] = m.output
	}
	raw, err := json.Marshal(data)
	if err != nil || len(raw) > 16000 {
		return nil
	}
	text := string(raw)
	return &text
}

func (m *Chat) ToolRetry() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.toolRetries++
}
func (m *Chat) Compression(n int) {
	if m == nil || n <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.compressions++
	m.trimmedTokens += n
}
