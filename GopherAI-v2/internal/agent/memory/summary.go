package memory

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
	"GopherAI/model"
	"context"
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

type promptHistory = model.PromptHistory

type Store interface {
	LoadSummary(context.Context, history.Scope) (model.SessionSummary, error)
	Overflow(context.Context, history.Scope, uint, uint, int, bool) ([]model.PromptHistory, error)
	LastPromptTokens(context.Context, history.Scope, int) int
	Prepare(context.Context, history.Scope, model.SessionSummary) (memorypolicy.Version, []string, error)
	Save(context.Context, model.SessionSummary, memorypolicy.Version, []memorypolicy.Input, memorypolicy.SummaryMode) error
	RecordAttempt(context.Context, history.Scope, memorypolicy.Version, time.Time) error
	PromptMemories(context.Context, history.Scope, model.Message) ([]model.SessionMemory, uint64, error)

	MemoryGroupStates(context.Context, history.Scope, []string) (map[string]string, uint64, error)
	MemoryGroupIDs(context.Context, history.Scope, []uint) (map[uint]string, error)
}

type Manager struct {
	store     Store
	summarize Summarizer
	// Now 返回判断退避窗口时使用的当前时间，默认 time.Now；测试可以替换它模拟退避过程。
	Now        func() time.Time
	inFlight   sync.Map
	mu         sync.Mutex
	closed     bool
	jobs       sync.WaitGroup
	jobContext context.Context
	cancelJobs context.CancelFunc
}

func New(store Store, summarize Summarizer) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{store: store, summarize: summarize, Now: time.Now, jobContext: ctx, cancelJobs: cancel}
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.cancelJobs()
	m.mu.Unlock()
	m.waitIdle()
}

// waitIdle 等待进行中的后台摘要任务结束，服务关闭和测试都依赖它确认任务已经释放。
func (m *Manager) waitIdle() { m.jobs.Wait() }

// currentTime 返回管理器判断退避窗口所用的当前时间。
func (m *Manager) currentTime() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// inBackoff 表示同一摘要版本下的失败仍在退避窗口内。资料范围或记忆变化会提升摘要版本，
// 旧失败记录不再阻塞，可以按新范围重新判断是否生成摘要。
func (m *Manager) inBackoff(summary model.SessionSummary, version memorypolicy.Version) bool {
	if summary.LastAttemptAt.IsZero() || summary.AttemptRevision != version.SummaryRevision {
		return false
	}
	return m.currentTime().Sub(summary.LastAttemptAt) < summaryBackoff
}

const (
	// 单轮输入预算：估算输入或上一轮真实 prompt_tokens 达到该值就压缩。
	// 压缩余量：一次压到剩余溢出低于该值，避免小步频繁重写摘要。
	summaryHeadroom = 6000
	// 摘要失败后的退避窗口，期间不再尝试生成摘要。
	summaryBackoff = 10 * time.Minute
	// history.ScanRows 单次扫描的溢出消息上限，避免超长会话一次读入过多行。
	// promptStaticTokens 是系统提示、工具定义等固定开销的估算。
	// 压缩预算是按整条输入算的，这些内容每轮都在，不能漏掉。
	promptStaticTokens = 1200
	// 摘要生成超时。超时或失败时退回纯滑窗，不阻塞发送。
	summaryTimeout = 30 * time.Second
	summaryPrefix  = "早期摘要（仅供理解话题和指代）\n"

	// lastPromptTokens 取最近 promptTokenSamples 轮里最大的真实输入 token 数，
	// 避免单轮流式取不到用量时漏触发一次压缩。
	promptTokenSamples = 5
)

// summaryMessage 渲染摘要系统消息；有覆盖范围时提示可以用 expand_turn 展开原文。
func SummaryMessage(summary model.SessionSummary) string {
	content := summaryPrefix + summary.Content
	if summary.UpToTurn > 0 {
		content += "（覆盖至 T" + strconv.FormatUint(uint64(summary.UpToTurn), 10) +
			"，摘要已明确回答时直接使用，无需重复检索。仅需原文或缺少细节时用 expand_turn，填 T 编号或序号，第 1 轮填 ordinal=1。）"
	}
	return content
}

// shouldSummarize 判定是否需要压缩一次。
// estimatedTokens 是折叠区加窗口原文的估算，lastPromptTokens 是上一轮的真实输入 token 数，
// 没有记录时为 0，此时只看估算。失败退避窗口由调用方单独判断。
func shouldSummarize(hasOverflow bool, estimatedTokens, lastPromptTokens int) bool {
	if !hasOverflow {
		return false
	}
	return lastPromptTokens >= history.TokenBudget || estimatedTokens >= history.TokenBudget
}

// uncovered 过滤掉已经被摘要覆盖的轮次，顺序与输入一致。
func Uncovered(rows []promptHistory, upTo uint) []promptHistory {
	if upTo == 0 {
		return rows
	}
	kept := make([]promptHistory, 0, len(rows))
	for i := range rows {
		if rows[i].TurnID > upTo {
			kept = append(kept, rows[i])
		}
	}
	return kept
}

// ascending 把倒序的行翻成按时间升序，供摘要批次选取使用。
func ascending(rows []promptHistory) []promptHistory {
	out := make([]promptHistory, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		out = append(out, rows[i])
	}
	return out
}

// selectSummaryBatch 从最旧的未覆盖消息开始累加，直到剩余估算低于 headroom，
// 最后补齐整轮，避免把同一轮拆开。剩余一开始就低于 headroom 时只压最旧的一整轮。
func selectSummaryBatch(rows []promptHistory, headroom int) (batch []promptHistory, upTo uint, tokens int) {
	total := history.TotalTokens(rows)
	end := -1
	for i := range rows {
		tokens += history.MessageTokens(rows[i].Message)
		end = i
		if total-tokens < headroom {
			break
		}
	}
	if end < 0 {
		return nil, 0, 0
	}
	upTo = rows[end].TurnID
	for end+1 < len(rows) && rows[end+1].TurnID == upTo {
		end++
		tokens += history.MessageTokens(rows[end].Message)
	}
	return rows[:end+1], upTo, tokens
}

// summaryInput 按与原文窗口相同的规则过滤助手回复，并收集摘要涉及的文档。
func summaryInput(batch []promptHistory, allowed []uint, previous []uint) ([]*schema.Message, []uint) {
	input := make([]*schema.Message, 0, len(batch))
	documents := append([]uint{}, previous...)
	scope := history.Scope{DocumentIDs: allowed}
	for i := range batch {
		entry := &batch[i]
		text := strings.TrimSpace(entry.Content)
		if !entry.IsUser {
			if !history.AllowsAssistant(scope, entry) {
				continue
			}
			text = strings.TrimSpace(citation.WithoutDocumentMarkers(text))
			documents = append(documents, entry.ContextDocumentIDs...)
		}
		if text == "" || memorypolicy.Sensitive(text) {
			continue
		}
		if entry.IsUser {
			msg := schema.UserMessage(text)
			msg.Extra = map[string]any{SummarySourceID: entry.ID}
			input = append(input, msg)
		} else {
			input = append(input, schema.AssistantMessage(text, nil))
		}
	}
	slices.Sort(documents)
	return input, slices.Compact(documents)
}

// summaryCandidates 选出本次摘要要压的连续批次。
// 溢出区足够大时只压溢出区，避免顺手把窗口也压掉；溢出区为空或很小时，
// 把窗口最早的轮次续在溢出区之后一起压，一次压到剩余低于余量。
// 这里必须「续在后面」而不是「替换成窗口」：如果候选直接从窗口开始，
// selectSummaryBatch 返回的 UpToTurn 会越过尚未摘要的溢出轮次，这些轮次随后
// 既不在摘要、也不在折叠区（折叠区从 UpToTurn 之后查），等于从上下文里消失。
func summaryCandidates(overflow, window []promptHistory, estimated int) []promptHistory {
	extend := len(overflow) == 0 ||
		(len(overflow) <= history.ScanRows && history.TotalTokens(overflow) < summaryHeadroom && estimated >= history.TokenBudget)
	if !extend {
		return overflow
	}
	merged := make([]promptHistory, 0, len(overflow)+len(window))
	merged = append(merged, overflow...)
	merged = append(merged, ascending(window)...)
	return merged
}

// summaryRefresh 是一次摘要刷新，以及刷新前顺带读到的溢出区行。
// 上下文构建可以复用 Overflow 作为折叠区展示数据，省掉第二次查询；
// OverflowComplete 为 false 表示溢出区超过扫描上限，展示仍需单独取最近的一批。
type RefreshResult struct {
	Summary          model.SessionSummary
	Overflow         []promptHistory
	OverflowLoaded   bool
	OverflowComplete bool
}

// Manager 防止同一会话同时跑多个后台摘要。
// 项目按单 Go 实例部署，进程内标记足够；后台摘要失败或超时后自动释放。

// refreshSummary 在需要时压缩一次。任何失败都保留旧摘要并退回纯滑窗。
// 优先压溢出区；溢出区为空、或溢出区本来就很小而窗口本身仍超预算时，把窗口最早的轮次续在后面一起压。
// 摘要模型调用放到后台，当前请求不等待；下一次请求使用新摘要。
func (m *Manager) Refresh(ctx context.Context, requestID string, scope history.Scope, question model.Message, recent []promptHistory, boundary uint, hasOverflow bool) RefreshResult {
	userName := scope.UserName
	summary, err := m.store.LoadSummary(ctx, scope)
	if err != nil {
		log.Printf("auto chat request=%s load summary: %v", requestID, err)
		// 摘要读不到时仍让上下文构建自己取折叠区，保持纯滑窗兜底。
		return RefreshResult{}
	}
	if !scope.CanRefreshSummary() || summary.UpToTurn >= scope.QuestionID {
		return RefreshResult{Summary: summary}
	}
	// 资料范围变化后旧摘要依赖了被排除的资料：按当前允许读取的历史重建。
	// 新摘要写入成功前数据库保留原记录，本轮上下文继续用符合范围的原文兜底。
	rebuild := history.NeedsSummaryRebuild(scope, summary)
	base := summary
	if rebuild {
		base = model.SessionSummary{SessionID: summary.SessionID, UserName: summary.UserName, LastAttemptAt: summary.LastAttemptAt}
	}
	mode := memorypolicy.SummaryIncremental
	if rebuild {
		mode = memorypolicy.SummaryRebuild
	}
	var overflow []promptHistory
	complete := true
	if hasOverflow && base.UpToTurn < boundary {
		overflow, err = m.store.Overflow(ctx, scope, base.UpToTurn, boundary, history.ScanRows+1, false)
		if err != nil {
			log.Printf("auto chat request=%s load overflow history: %v", requestID, err)
			return RefreshResult{Summary: base}
		}
		complete = len(overflow) <= history.ScanRows
	}
	window := Uncovered(recent, base.UpToTurn)
	estimated := promptStaticTokens + history.TotalTokens(overflow) + history.TotalTokens(window) + history.MessageTokens(question)

	keep := func() RefreshResult {
		return RefreshResult{Summary: base, Overflow: overflow, OverflowLoaded: true, OverflowComplete: complete}
	}
	candidates := summaryCandidates(overflow, window, estimated)
	byMemory := memoryRowsReady(overflow)
	last := 0
	if len(candidates) > 0 && estimated < history.TokenBudget {
		last = m.store.LastPromptTokens(ctx, scope, promptTokenSamples)
	}
	byTokens := shouldSummarize(len(candidates) > 0, estimated, last)
	if !byMemory && !byTokens {
		return keep()
	}
	batch, upTo, tokens := selectSummaryBatch(candidates, summaryHeadroom)
	if byMemory && !byTokens {
		batch, upTo, tokens = memoryBatch(overflow)
	}
	if batch == nil {
		return keep()
	}
	if _, loaded := m.inFlight.LoadOrStore(question.SessionID, struct{}{}); loaded {
		return keep()
	}
	version, keys, err := m.store.Prepare(ctx, scope, summary)
	if err != nil {
		m.inFlight.Delete(question.SessionID)
		if !errors.Is(err, memorypolicy.ErrSummaryStale) {
			log.Printf("auto chat request=%s load summary memory state: %v", requestID, err)
		}
		return keep()
	}
	// 同一资料范围的摘要失败进入退避窗口，期间不再请求摘要模型，避免每轮重复等待超时。
	// 版本在 Prepare 里与当前会话一起读取，范围变化后不会用旧失败记录阻塞新范围。
	if m.inBackoff(summary, version) {
		m.inFlight.Delete(question.SessionID)
		return keep()
	}
	previous := base.Content
	input, documents := summaryInput(batch, scope.DocumentIDs, base.DocumentIDs)
	updated := model.SessionSummary{
		SessionID: question.SessionID, UserName: userName, UpToTurn: upTo,
		Content: previous, DocumentIDs: documents, LastAttemptAt: time.Unix(0, 0).UTC(),
	}
	if len(input) == 0 {
		defer m.inFlight.Delete(question.SessionID)
		// 重建时没有可压缩的历史，保留数据库中的原记录，等后续对话再继续。
		if !rebuild {
			if err := m.store.Save(ctx, updated, version, nil, mode); err != nil {
				log.Printf("auto chat request=%s save summary: %v", requestID, err)
			}
		}
		return keep()
	}
	// 摘要生成放到后台，当前请求不再等待模型；下一次请求使用新摘要。
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.inFlight.Delete(question.SessionID)
		return keep()
	}
	m.jobs.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.jobs.Done()
		defer m.inFlight.Delete(question.SessionID)
		jobCtx, meter := metrics.Start(m.jobContext, time.Now(), requestID, false)
		status := "generation_failed"
		defer func() { meter.LogSummary(status) }()
		summaryCtx, cancel := context.WithTimeout(budget.Start(jobCtx, requestID+"/summary", ""), summaryTimeout)
		content, err := m.summarize(summaryCtx, previous, input, keys)
		cancel()
		if err != nil {
			log.Printf("auto chat request=%s summarize failed: %v", requestID, err)
			// 只记录失败时间和所属版本，原摘要正文和更新时间保持不变。
			saveCtx, saveCancel := context.WithTimeout(jobCtx, 5*time.Second)
			defer saveCancel()
			if saveErr := m.store.RecordAttempt(saveCtx, scope, version, m.currentTime()); saveErr != nil {
				log.Printf("auto chat request=%s record summary attempt: %v", requestID, saveErr)
			}
			return
		}
		if !memorypolicy.Sensitive(content.Summary) {
			updated.Content = content.Summary
		}
		saveCtx, saveCancel := context.WithTimeout(jobCtx, 5*time.Second)
		defer saveCancel()
		if err := m.store.Save(saveCtx, updated, version, acceptedMemories(content.Memories, batch), mode); err != nil {
			if errors.Is(err, memorypolicy.ErrSummaryStale) {
				status = "superseded"
				return
			}
			status = "save_failed"
			log.Printf("auto chat request=%s save summary: %v", requestID, err)
			return
		}
		status = "completed"
		log.Printf("auto chat request=%s summary updated up_to_turn=%d tokens=%d runes=%d estimated=%d last_prompt_tokens=%d",
			requestID, upTo, tokens, utf8.RuneCountInString(updated.Content), estimated, last)
	}()
	return keep()
}
