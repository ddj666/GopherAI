package prompt

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/history"
	"GopherAI/internal/agent/memory"
	"GopherAI/internal/agent/tool"
	"GopherAI/model"

	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"

	"github.com/cloudwego/eino/schema"
)

type promptHistory = model.PromptHistory

type Store interface {
	Recent(context.Context, history.Scope, int) ([]model.PromptHistory, error)
	Overflow(context.Context, history.Scope, uint, uint, int, bool) ([]model.PromptHistory, error)
	TurnRows(context.Context, history.Scope, uint) ([]model.PromptHistory, error)
	ResolveOrdinal(context.Context, history.Scope, uint) (uint, error)
	SearchEarlier(context.Context, history.Scope, []string) ([]model.PromptHistory, error)
}

type Builder struct {
	store    Store
	memory   *memory.Manager
	imageURL func(string, string) (string, error)
}

func New(store Store, memories *memory.Manager, imageURL func(string, string) (string, error)) *Builder {
	return &Builder{store: store, memory: memories, imageURL: imageURL}
}

type Input struct {
	Policy          tool.ContextPolicy
	NoHistoryLookup bool
	NewSession      bool
	RequestID       string
	UserName        string
	Question        model.Message
	DocumentIDs     []uint
	Retry           bool
	// MemorySnapshot 是原问答保存的记忆快照，MemorySnapshotVersion 是它的格式版本；
	// 两者只用于重新生成旧问题。
	MemorySnapshot        string
	MemorySnapshotVersion int
}

// memoryPreamble 是记忆块在系统消息里的固定开头说明。
const memoryPreamble = "会话记忆（本轮可用，用户最新决定优先。先前问题的临时限制只适用于当时那一轮，当前询问已保存的偏好时直接依据下列记录）\n"

type Context struct {
	EarlierInFull bool
	Messages      []*schema.Message
	DocumentIDs   []uint
	Scope         history.Scope
	// Memory 是本轮实际注入模型的结构化记忆，调用方据此保存问答记忆快照。
	Memory memory.Selection
	// MemoryMessage 是记忆块在 Messages 里的下标，-1 表示本轮没有注入记忆。
	MemoryMessage int
	// documents 是除记忆之外的本轮资料。记忆引用的资料单独记录，
	// 事项被删除时只移除记忆带来的部分，不影响对话本身引用的资料。
	documents []uint
}

// ApplyMemory 用重新核对后的记忆替换本轮上下文里的记忆块。
// 保存快照时发现事项已被删除，用它在正式调用模型前同步移除，保证上下文与快照一致：
// 记忆块和记忆引用的资料一起失效，其余资料保持不变。
func (c *Context) ApplyMemory(selection memory.Selection) {
	if c.MemoryMessage >= 0 && c.MemoryMessage < len(c.Messages) {
		if selection.Text == "" {
			c.Messages = append(c.Messages[:c.MemoryMessage], c.Messages[c.MemoryMessage+1:]...)
			c.MemoryMessage = -1
		} else {
			c.Messages[c.MemoryMessage] = schema.SystemMessage(memoryPreamble + selection.Text)
		}
	}
	all := append(append([]uint{}, c.documents...), selection.Documents...)
	slices.Sort(all)
	c.DocumentIDs = slices.Compact(all)
	c.Memory = selection
}

func (b *Builder) Build(ctx context.Context, input Input) (Context, error) {
	defer metrics.From(ctx).Track(metrics.Context)()
	requestID, question := input.RequestID, input.Question
	scope := history.Scope{
		UserName: input.UserName, SessionID: question.SessionID, QuestionID: question.ID,
		QuestionCreatedAt: question.CreatedAt, DocumentIDs: slices.Clone(input.DocumentIDs), Retry: input.Retry,
	}
	policy := input.Policy
	if policy.ExcludeDocumentEvidence {
		// Only restrict history and memory reads. Never mutate the session selection.
		scope.DocumentIDs = nil
		scope.ReadOnlySummary = true
	}
	loadHistory := !input.NewSession && !policy.ExcludePriorHistory
	var recent []model.PromptHistory
	if loadHistory {
		var err error
		recent, err = b.store.Recent(ctx, scope, history.WindowTurns)
		if err != nil {
			return Context{}, err
		}
	}
	boundary, keep, hasOverflow := turnBoundary(recent, history.WindowTurns)
	recent = recent[:keep]
	var refresh memory.RefreshResult
	if loadHistory {
		refresh = b.memory.Refresh(ctx, requestID, scope, question, recent, boundary, hasOverflow)
	}
	summary := refresh.Summary
	summaryIncluded := history.AllowsSummary(scope, summary)
	var covered uint
	if summaryIncluded {
		covered = summary.UpToTurn
	}
	// 允许展开的范围：折叠区边界与摘要覆盖上界取较大值；窗口内的轮次不再重复展开。
	expandBefore := boundary
	if covered != 0 && covered >= expandBefore {
		expandBefore = covered + 1
	}
	// 已经被摘要覆盖的轮次不再留在原文窗口里，避免同一轮既在摘要又在窗口。
	window := memory.Uncovered(recent, covered)
	messages := make([]*model.Message, 0, len(window)+1)
	contextIDs := []uint{}
	type visibleRow struct {
		id        uint
		documents []uint
	}
	var turns []visibleRow
	for i := len(window) - 1; i >= 0; i-- {
		entry := window[i]
		if !entry.IsUser {
			if !history.AllowsAssistant(scope, &entry) {
				continue
			}
			entry.Content = citation.WithoutDocumentMarkers(entry.Content)
		} else if strings.Contains(entry.Content, "记忆") && tool.ParseRouting(entry.Content).Context.ExcludeMemory {
			// Preserve the original question as quoted history, not a directive
			// to suppress an authorized memory on every later turn.
			entry.Content = "【历史提问，以下临时限制仅对这条历史提问有效】\n" + entry.Content + "\n【历史提问结束】"
		}
		row := visibleRow{id: entry.TurnID}
		if !entry.IsUser {
			row.documents = entry.ContextDocumentIDs
		}
		turns = append(turns, row)
		messages = append(messages, &entry.Message)
	}
	messages = append(messages, &question)
	prompt := schemaMessages(messages)
	attached := -1
	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i]
		if !message.IsUser || message.ImageID == "" {
			continue
		}
		url, err := b.imageURL(scope.UserName, message.ImageID)
		if i < len(messages)-1 && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Context{}, err
		}
		attachPromptImage(prompt[i], url)
		attached = i
		break
	}
	// 只重发最近一张仍存在的图；更早的图不重发，但必须标出来，
	// 否则模型会把「没看到图」当成「这一轮没有图」。
	markOmittedImages(messages, prompt, attached)
	// 系统消息固定按「摘要、折叠区」的顺序排在窗口原文之前，位置不变时前缀保持稳定。
	prefix := make([]*schema.Message, 0, 3)
	memoryMessage := -1
	selection, memoryErr := b.selectMemory(ctx, scope, question, input)
	if memoryErr != nil {
		log.Printf("auto chat request=%s load session memories: %v", requestID, memoryErr)
		selection = memory.Selection{}
	} else if selection.Text != "" {
		memoryMessage = len(prefix)
		prefix = append(prefix, schema.SystemMessage(memoryPreamble+selection.Text))
	}
	if summaryIncluded {
		prefix = append(prefix, schema.SystemMessage(memory.SummaryMessage(summary)))
		contextIDs = append(contextIDs, summary.DocumentIDs...)
	}
	foldLines, foldFirst, foldLast := 0, uint(0), uint(0)
	foldTruncated := false
	earlierInFull := false
	var folded []foldBlock
	var originalLines int
	if hasOverflow {
		// 必须在 refreshSummary 之后渲染：摘要可能刚更新，UpToTurn 前移后折叠区随之缩小。
		// 溢出区没超过扫描上限时，refreshSummary 已经把它完整读出来了，直接复用，
		// 省掉每轮第二次查询；超过上限才单独取最近的一批行展示。
		var rows []promptHistory
		var truncated bool
		if refresh.OverflowLoaded && refresh.OverflowComplete && covered == summary.UpToTurn {
			rows = memory.Uncovered(refresh.Overflow, covered)
		} else {
			var err error
			rows, err = b.store.Overflow(ctx, scope, covered, boundary, history.ScanRows+1, true)
			if err != nil {
				// 读不到折叠区就退回纯滑窗，不阻塞发送。
				log.Printf("auto chat request=%s load folded history: %v", requestID, err)
				rows = nil
			} else {
				rows, truncated = foldRows(rows)
			}
		}
		if len(rows) > 0 {
			foldFirst, foldLast = rows[0].TurnID, rows[len(rows)-1].TurnID
		}
		foldTruncated = truncated
		if blocks, complete := foldBlocks(rows, scope.DocumentIDs, truncated, covered, input.NoHistoryLookup); len(blocks) > 0 {
			folded = blocks
			lines, _ := flattenFold(blocks)
			earlierInFull = complete
			foldLines = len(lines)
			originalLines = foldLines
			prefix = append(prefix, schema.SystemMessage(foldedPrefix+strings.Join(lines, "\n")))
		}
	}
	// Trim only before snapshot persistence. Keep memory, summary and the current user message intact.
	limit := budget.For(question.Content).HistoryLimit()
	cost := func() int {
		head, _ := budget.Estimate(prefix)
		body, _ := budget.Estimate(prompt)
		return head + body
	}
	original := cost()
	if original > limit && foldLines > 0 {
		last := len(prefix) - 1
		for cost() > limit && len(folded) > 1 {
			folded = folded[len(folded)/2:]
			lines, _ := flattenFold(folded)
			foldLines = len(lines)
			prefix[last] = schema.SystemMessage(foldedPrefix + strings.Join(lines, "\n"))
		}
		if cost() > limit {
			prefix = prefix[:last]
			foldLines = 0
			folded = nil
		}
		earlierInFull = false
	}
	// Replace a prior attachment with its authorized lookup handle before evicting a whole turn.
	if attached >= 0 && attached < len(prompt)-1 && cost() > limit {
		prior := messages[attached]
		prompt[attached] = schema.UserMessage(prior.Content + omittedImageMarker(prior.ImageID))
	}
	var removed []uint
	for len(turns) > 0 && cost() > limit {
		id := turns[0].id
		for len(turns) > 0 && turns[0].id == id {
			turns = turns[1:]
			prompt = prompt[1:]
		}
		removed = append(removed, id)
		expandBefore = max(expandBefore, id+1)
		earlierInFull = false
	}
	if !input.NoHistoryLookup && !earlierInFull && (len(removed) > 0 || foldLines < originalLines) {
		notice := fmt.Sprintf("较早对话已省略，可检索历史或用 expand_turn 展开 T%d 之前的轮次。", expandBefore)
		if len(removed) > 0 {
			notice += fmt.Sprintf("本次移出的轮次编号 %v。", removed)
		}
		for _, text := range []string{notice, "较早对话已省略。"} {
			prefix = append(prefix, schema.SystemMessage(text))
			if cost() <= limit {
				break
			}
			prefix = prefix[:len(prefix)-1]
		}
	}
	budget.RecordTrim(ctx, original-cost())
	priorImage := attached >= 0 && attached < len(messages)-1 && slices.ContainsFunc(prompt, func(m *schema.Message) bool { return len(m.MultiContent) > 0 })
	metrics.From(ctx).ContextShape(summaryIncluded, priorImage, foldLines, len(prompt)-1)
	log.Printf("auto chat request=%s context summary=%v up_to=%d fold_lines=%d fold_first=%d fold_last=%d truncated=%v window=%d expand_before=%d",
		requestID, summaryIncluded, summary.UpToTurn, foldLines, foldFirst, foldLast, foldTruncated, len(window), expandBefore)
	prompt = append(prefix, prompt...)
	scope.ExpandBefore = expandBefore
	for _, row := range turns {
		contextIDs = append(contextIDs, row.documents...)
	}
	_, foldIDs := flattenFold(folded)
	contextIDs = append(contextIDs, foldIDs...)
	all := append(append([]uint{}, contextIDs...), selection.Documents...)
	slices.Sort(all)
	return Context{
		EarlierInFull: earlierInFull, Messages: prompt, DocumentIDs: slices.Compact(all), Scope: scope,
		Memory: selection, MemoryMessage: memoryMessage, documents: contextIDs,
	}, nil
}

// selectMemory 选择本轮注入的记忆。重新生成旧问题时优先还原当时的快照；
// 老数据没有快照时按原问题之前的历史实时选择，兼容旧记录。
func (b *Builder) selectMemory(ctx context.Context, scope history.Scope, question model.Message, input Input) (memory.Selection, error) {
	if input.Policy.ExcludeMemory || input.Policy.ExcludePriorHistory {
		return memory.Selection{}, nil
	}
	if input.Retry {
		snapshot, present, err := memory.DecodeSnapshot(input.MemorySnapshot, input.MemorySnapshotVersion)
		if err != nil {
			// 保留原记录，本轮不注入结构化记忆，避免把后来产生的事项当成当时的记忆。
			log.Printf("auto chat request=%s restore memory snapshot: %v", input.RequestID, err)
			return memory.Selection{}, nil
		}
		if present {
			return b.memory.Restore(ctx, scope, snapshot)
		}
	}
	return b.memory.Select(ctx, scope, question)
}

// turnBoundary 从倒序的历史行里找出最近 turns 个不同轮次的边界。
// 返回边界轮次、需要保留的行数和是否真的找到了 turns 个轮次。
// 同一轮的行在倒序结果里相邻，找到第 turns 个轮次后要把它剩余的行一起保留。
func turnBoundary(rows []promptHistory, turns int) (boundary uint, keep int, ok bool) {
	if turns <= 0 || len(rows) == 0 {
		return 0, len(rows), false
	}
	seen := 0
	var current uint
	for i := range rows {
		if i == 0 || rows[i].TurnID != current {
			seen++
			current = rows[i].TurnID
			if seen == turns {
				keep = i + 1
				for keep < len(rows) && rows[keep].TurnID == current {
					keep++
				}
				return current, keep, true
			}
		}
	}
	return 0, len(rows), false
}

// 将数据库消息转换为 schema 消息（供 AI 使用）
func schemaMessages(msgs []*model.Message) []*schema.Message {
	schemaMsgs := make([]*schema.Message, 0, len(msgs))
	for _, m := range msgs {
		role := schema.Assistant
		if m.IsUser {
			role = schema.User
		}
		schemaMsgs = append(schemaMsgs, &schema.Message{
			Role:    role,
			Content: m.Content,
		})
	}
	return schemaMsgs
}
