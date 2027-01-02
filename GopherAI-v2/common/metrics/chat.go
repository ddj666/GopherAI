package metrics

import (
	"context"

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
	firstCandidate, firstVerified                                 *int64
	verification, bufferWait                                      time.Duration
	toolSamples                                                   []ToolTiming
	reused                                                        int
	completion                                                    Completion
	modelDetails                                                  []ModelDetail
	save                                                          persistence
	delivery                                                      Delivery
	httpAttempts                                                  []func() HTTPAttempt
	counters                                                      [counterCount]int
	summaryIncluded, priorImage                                   bool
	foldedLines, windowMessages                                   int
	prefix                                                        []map[string]any
	logical, retries, rejected, canceled                          int
	queue                                                         time.Duration
	retrievals                                                    []Retrieval
	usage                                                         [modelStageCount]stageUsage
	observe                                                       func(map[string]any)
	mu                                                            sync.Mutex
	started                                                       time.Time
	firstText, firstDecision, finalFirstText                      *int64
	times                                                         [stageCount]time.Duration
	requestID, executionID                                        string
	stream                                                        bool
	toolRetries, compressions, trimmedTokens                      int
	modelCalls, toolCalls, summaryCalls, fallbackCount            int
	decisionRounds, ragSections                                   int
	unknownInput, unknownOutput                                   bool
	missingUsage, missingCache                                    int
	cache                                                         cacheTotals
	input, output                                                 int64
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

// ContextShape records only the final prompt structure, never content or IDs.
func (m *Chat) ContextShape(summary, image bool, folded, window int) {
	if m == nil || m.observe == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.summaryIncluded, m.priorImage, m.foldedLines, m.windowMessages = summary, image, folded, window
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

// BindExecution associates only an admitted generation with its request.
// A duplicate replay does not start an execution.
func (m *Chat) BindExecution(id string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.executionID = id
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
		if m.stream {
			m.delivery.fields(values)
		}
		if m.executionID != "" {
			values["execution_id"] = m.executionID
		}
		m.save.fields(values)
		if c := m.completion; c.Reason != "" {
			values["completion_reason"] = c.Reason
			values["evidence_required"], values["evidence_confirmed"], values["evidence_missing"] = c.Required, c.Confirmed, c.Missing
		}
		values["first_decision_ms"], values["final_first_text_ms"] = m.firstDecision, m.finalFirstText
		values["stream"], values["first_text_ms"] = m.stream, m.firstText
		values["tool_calls"], values["fallback_count"] = m.toolCalls, m.fallbackCount
		values["decision_rounds"], values["rag_sections"] = m.decisionRounds, m.ragSections
		if len(m.retrievals) > 0 {
			values["rag_searches"] = m.retrievals
		}
		for i, name := range counterNames {
			values[name] = m.counters[i]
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
	values["review_count"] = m.usage[AnswerReview].calls
	values["gateway_attempts"] = len(m.modelDetails)
	values["model_groups"] = m.modelGroups()
	if len(m.modelDetails) > 0 {
		values["model_cost"] = estimate(m.modelDetails)
		values["model_attempts"] = m.modelDetails
	}
	if len(m.httpAttempts) > 0 {
		rows := make([]HTTPAttempt, 0, len(m.httpAttempts))
		for _, snapshot := range m.httpAttempts {
			rows = append(rows, snapshot())
		}
		values["http_attempts"] = rows
	}
	if len(m.prefix) > 0 {
		values["prefix_diagnostics"] = m.prefix
	}
	values["db_groups"] = groups
	if m.modelCalls > 0 && !m.unknownInput {
		values["input_tokens"] = m.input
	}
	if m.modelCalls > 0 && !m.unknownOutput {
		values["output_tokens"] = m.output
	}
	m.cache.fields(values, m.modelCalls, m.input)
	attrs := make([]slog.Attr, 0, len(values))
	for key, value := range values {
		attrs = append(attrs, slog.Any(key, value))
	}
	chatLogger.LogAttrs(context.Background(), slog.LevelInfo, event, attrs...)
	if m.observe != nil && event == "chat_metrics" {
		values["summary_included"], values["prior_image"] = m.summaryIncluded, m.priorImage
		values["folded_lines"], values["window_messages"] = m.foldedLines, m.windowMessages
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
	case "retry":
		m.retries++
	case "reject":
		m.rejected++
	case "cancel":
		m.canceled++
	}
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
