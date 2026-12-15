package memory

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
	"GopherAI/model"

	"github.com/cloudwego/eino/schema"
)

// SaveEvent 是一次后台摘要结果写入。测试线程通过它确认后台任务已经结束，不再轮询共享字段。
type SaveEvent struct {
	Summary    model.SessionSummary
	Mode       memorypolicy.SummaryMode
	Version    memorypolicy.Version
	Candidates []memorypolicy.Input
	AttemptAt  time.Time
	Err        error
}

// fakeStore 记录摘要读取和写入。后台摘要任务与测试线程共用同一份状态，所有读写都走互斥锁。
type fakeStore struct {
	mu sync.Mutex

	summary     model.SessionSummary
	version     memorypolicy.Version
	overflow    []model.PromptHistory
	lastToken   int
	groupStates map[string]string
	groups      map[uint]string
	saveErr     error

	prepareCalls    int
	saveCalls       int
	attemptCalls    int
	savedSummary    model.SessionSummary
	savedMode       memorypolicy.SummaryMode
	savedCandidates []memorypolicy.Input

	events chan SaveEvent
}

func newFakeStore(summary model.SessionSummary, overflow []model.PromptHistory) *fakeStore {
	return &fakeStore{
		summary:  summary,
		overflow: overflow,
		version:  memorypolicy.Version{MemoryRevision: 1, SummaryRevision: 1},
		events:   make(chan SaveEvent, 8),
	}
}

func (f *fakeStore) LoadSummary(context.Context, history.Scope) (model.SessionSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.summary, nil
}

func (f *fakeStore) Overflow(context.Context, history.Scope, uint, uint, int, bool) ([]model.PromptHistory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.overflow, nil
}

func (f *fakeStore) LastPromptTokens(context.Context, history.Scope, int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastToken
}

func (f *fakeStore) Prepare(context.Context, history.Scope, model.SessionSummary) (memorypolicy.Version, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prepareCalls++
	return f.version, nil, nil
}

func (f *fakeStore) Save(_ context.Context, summary model.SessionSummary, version memorypolicy.Version, candidates []memorypolicy.Input, mode memorypolicy.SummaryMode) error {
	f.mu.Lock()
	f.saveCalls++
	event := SaveEvent{Summary: summary, Mode: mode, Version: version, Candidates: candidates}
	var err error
	switch {
	case f.saveErr != nil:
		err = f.saveErr
	case version != f.version:
		err = memorypolicy.ErrSummaryStale
	default:
		f.savedSummary, f.savedMode, f.savedCandidates = summary, mode, candidates
		f.summary = summary
	}
	f.mu.Unlock()
	event.Err = err
	f.events <- event
	return err
}

func (f *fakeStore) RecordAttempt(_ context.Context, _ history.Scope, version memorypolicy.Version, attemptedAt time.Time) error {
	f.mu.Lock()
	f.attemptCalls++
	event := SaveEvent{Version: version, AttemptAt: attemptedAt}
	var err error
	if version != f.version {
		err = memorypolicy.ErrSummaryStale
	} else {
		f.summary.LastAttemptAt, f.summary.AttemptRevision = attemptedAt, version.SummaryRevision
	}
	event.Summary, event.Err = f.summary, err
	f.mu.Unlock()
	f.events <- event
	return err
}

func (f *fakeStore) PromptMemories(context.Context, history.Scope, model.Message) ([]model.SessionMemory, uint64, error) {
	return nil, 0, nil
}

func (f *fakeStore) MemoryGroupStates(_ context.Context, _ history.Scope, groupIDs []string) (map[string]string, uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	states := make(map[string]string, len(groupIDs))
	for _, id := range groupIDs {
		if status := f.groupStates[id]; status != "" {
			states[id] = status
		}
	}
	return states, 0, nil
}

func (f *fakeStore) MemoryGroupIDs(_ context.Context, _ history.Scope, ids []uint) (map[uint]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	groups := make(map[uint]string, len(ids))
	for _, id := range ids {
		if group := f.groups[id]; group != "" {
			groups[id] = group
		}
	}
	return groups, nil
}

func (f *fakeStore) current() model.SessionSummary {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.summary
}

func (f *fakeStore) saves() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saveCalls
}

func (f *fakeStore) setVersion(version memorypolicy.Version) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version = version
}

func (f *fakeStore) attempts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attemptCalls
}

func (f *fakeStore) prepares() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prepareCalls
}

func (f *fakeStore) saved() (model.SessionSummary, memorypolicy.SummaryMode, []memorypolicy.Input) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.savedSummary, f.savedMode, f.savedCandidates
}

// testClock 提供可控时间，退避用例据此直接模拟失败后的不同时刻。
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func newTestClock() *testClock {
	return &testClock{at: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// waitSave 等待一次后台摘要写入结果，超时只用于防止异常情况下测试一直等待。
func waitSave(t *testing.T, store *fakeStore) SaveEvent {
	t.Helper()
	select {
	case event := <-store.events:
		return event
	case <-time.After(3 * time.Second):
		t.Fatal("等待摘要保存超时")
		return SaveEvent{}
	}
}

func historyRow(id, turn uint, user bool, content string, documents []uint) model.PromptHistory {
	row := model.PromptHistory{Message: model.Message{ID: id, IsUser: user, Content: content}, TurnID: turn}
	if !user {
		row.TrackedDocuments = true
		row.ContextDocumentIDs = documents
	}
	return row
}

func rebuildScope(documents []uint) history.Scope {
	return history.Scope{UserName: "u", SessionID: "s", QuestionID: 10, DocumentIDs: documents}
}

func rebuildQuestion() model.Message {
	return model.Message{ID: 10, SessionID: "s", UserName: "u", IsUser: true, Content: "现在怎么办？"}
}

// M01：资料范围收窄后旧摘要不进入上下文，M02：按当前允许的资料重建摘要。
func TestRefreshRebuildsSummaryForCurrentScope(t *testing.T) {
	stored := model.SessionSummary{SessionID: "s", UserName: "u", UpToTurn: 4, Content: "旧摘要", DocumentIDs: []uint{7, 9}}
	overflow := []model.PromptHistory{historyRow(1, 1, false, "这份资料说明了预算 [D1]", []uint{7})}
	store := newFakeStore(stored, overflow)
	store.lastToken = history.TokenBudget

	manager := New(store, func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		return StructuredSummary{Summary: "仅依赖资料 7 的重建摘要"}, nil
	})
	defer manager.Close()

	result := manager.Refresh(context.Background(), "r1", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
	if result.Summary.Content != "" || len(result.Summary.DocumentIDs) != 0 {
		t.Fatalf("旧摘要不应进入上下文，得到 content=%q documents=%v", result.Summary.Content, result.Summary.DocumentIDs)
	}
	if event := waitSave(t, store); event.Err != nil {
		t.Fatalf("重建结果写入失败：%v", event.Err)
	}
	saved, mode, _ := store.saved()
	if mode != memorypolicy.SummaryRebuild {
		t.Fatalf("savedMode = %v, want SummaryRebuild", mode)
	}
	if saved.Content != "仅依赖资料 7 的重建摘要" {
		t.Fatalf("savedSummary.Content = %q", saved.Content)
	}
	for _, id := range saved.DocumentIDs {
		if id != 7 {
			t.Fatalf("重建摘要引用了范围外资料 %d", id)
		}
	}
	if saved.UpToTurn == 0 {
		t.Fatal("重建摘要没有推进覆盖位置")
	}
}

// M03：重建期间用户确认的新事项仍能提取并写入。
func TestRefreshAcceptsNewMemoriesWhileRebuilding(t *testing.T) {
	stored := model.SessionSummary{SessionID: "s", UserName: "u", UpToTurn: 4, Content: "旧摘要", DocumentIDs: []uint{7, 9}}
	overflow := []model.PromptHistory{historyRow(21, 1, true, "我们确定预算为3000元，后续按这个数执行", nil)}
	store := newFakeStore(stored, overflow)
	store.lastToken = history.TokenBudget

	manager := New(store, func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		return StructuredSummary{Summary: "重建摘要", Memories: []MemoryCandidate{
			{Kind: "decision", Key: "预算", Content: "确定预算为3000元", SourceMessageID: 21},
		}}, nil
	})
	defer manager.Close()

	manager.Refresh(context.Background(), "r2", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
	if event := waitSave(t, store); event.Err != nil {
		t.Fatalf("重建结果写入失败：%v", event.Err)
	}
	_, _, candidates := store.saved()
	if len(candidates) != 1 || candidates[0].Key != "预算" {
		t.Fatalf("重建期间的事项没有写入：%#v", candidates)
	}
}

// C02：后台结果版本过期时主线程收到过期错误，原摘要保持不变。
func TestRefreshDropsStaleRebuildResult(t *testing.T) {
	stored := model.SessionSummary{SessionID: "s", UserName: "u", UpToTurn: 4, Content: "当前摘要", DocumentIDs: []uint{7, 9}}
	store := newFakeStore(stored, []model.PromptHistory{historyRow(1, 1, false, "资料 7 [D1]", []uint{7})})
	store.lastToken = history.TokenBudget
	store.saveErr = memorypolicy.ErrSummaryStale

	manager := New(store, func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		return StructuredSummary{Summary: "晚到的重建结果"}, nil
	})
	defer manager.Close()

	manager.Refresh(context.Background(), "r3", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
	event := waitSave(t, store)
	if !errors.Is(event.Err, memorypolicy.ErrSummaryStale) {
		t.Fatalf("写入结果 = %v, want ErrSummaryStale", event.Err)
	}
	if current := store.current(); current.Content != "当前摘要" {
		t.Fatalf("过期结果覆盖了摘要：%q", current.Content)
	}
}

// M05：重建失败保留原摘要，退避窗口内不再请求摘要模型，窗口结束后恢复尝试。
func TestRefreshBacksOffAfterFailure(t *testing.T) {
	stored := model.SessionSummary{SessionID: "s", UserName: "u", UpToTurn: 4, Content: "原摘要", DocumentIDs: []uint{7, 9}}
	store := newFakeStore(stored, []model.PromptHistory{historyRow(1, 1, false, "资料 7 [D1]", []uint{7})})
	store.lastToken = history.TokenBudget
	clock := newTestClock()
	var calls atomic.Int64

	manager := New(store, func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		calls.Add(1)
		return StructuredSummary{}, errors.New("summarize failed")
	})
	manager.Now = clock.Now
	defer manager.Close()

	manager.Refresh(context.Background(), "r4", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
	event := waitSave(t, store)
	manager.waitIdle()
	if event.Summary.Content != "原摘要" {
		t.Fatalf("失败时应保留原摘要，得到 %q", event.Summary.Content)
	}
	if !event.AttemptAt.Equal(clock.Now()) {
		t.Fatalf("失败时间 = %v, want %v", event.AttemptAt, clock.Now())
	}
	if store.saves() != 0 {
		t.Fatalf("失败时不应写入摘要正文，写入 %d 次", store.saves())
	}
	if calls.Load() != 1 {
		t.Fatalf("首次尝试调用了 %d 次摘要模型", calls.Load())
	}

	windows := []struct {
		label   string
		advance time.Duration
	}{{"1 分钟", time.Minute}, {"9 分钟", 8 * time.Minute}}
	for _, window := range windows {
		clock.Advance(window.advance)
		manager.Refresh(context.Background(), "r5", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
		manager.waitIdle()
		if calls.Load() != 1 {
			t.Fatalf("退避窗口（失败后 %s）内又调用了摘要模型", window.label)
		}
		if store.attempts() != 1 || store.saves() != 0 {
			t.Fatalf("退避窗口（失败后 %s）内又写入了失败记录或摘要", window.label)
		}
	}

	clock.Advance(2 * time.Minute)
	manager.Refresh(context.Background(), "r6", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
	if event := waitSave(t, store); event.Err != nil {
		t.Fatalf("第二次尝试记录失败：%v", event.Err)
	}
	manager.waitIdle()
	if calls.Load() != 2 {
		t.Fatalf("退避结束后摘要模型调用次数 = %d, want 2", calls.Load())
	}
	if store.attempts() != 2 {
		t.Fatalf("失败记录次数 = %d, want 2", store.attempts())
	}
}

// M17：退避期间资料范围发生变化，新范围可以重新判断生成。
func TestRefreshIgnoresBackoffAfterScopeChange(t *testing.T) {
	stored := model.SessionSummary{SessionID: "s", UserName: "u", UpToTurn: 4, Content: "原摘要", DocumentIDs: []uint{7}}
	// 用用户行作为可压缩内容：本轮资料范围变化后它仍然可用。
	store := newFakeStore(stored, []model.PromptHistory{historyRow(21, 1, true, "我们确定预算为3000元，后续按这个数执行", nil)})
	store.lastToken = history.TokenBudget
	clock := newTestClock()
	var calls atomic.Int64

	manager := New(store, func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		calls.Add(1)
		return StructuredSummary{}, errors.New("summarize failed")
	})
	manager.Now = clock.Now
	defer manager.Close()

	manager.Refresh(context.Background(), "r7", rebuildScope([]uint{7}), rebuildQuestion(), nil, 5, true)
	if event := waitSave(t, store); event.Err != nil {
		t.Fatalf("首次失败记录写入异常：%v", event.Err)
	}
	manager.waitIdle()

	// 资料范围变化提升摘要版本后，即使仍在十分钟内也按新范围重新判断。
	clock.Advance(time.Minute)
	store.setVersion(memorypolicy.Version{MemoryRevision: 2, SummaryRevision: 2})
	manager.Refresh(context.Background(), "r8", rebuildScope([]uint{5}), rebuildQuestion(), nil, 5, true)
	if event := waitSave(t, store); event.Err != nil {
		t.Fatalf("新范围失败记录写入异常：%v", event.Err)
	}
	manager.waitIdle()
	if calls.Load() != 2 {
		t.Fatalf("新范围摘要模型调用次数 = %d, want 2", calls.Load())
	}
}

// M06：重试旧问题只读历史，不写摘要。
func TestRefreshLeavesSummaryAloneWhenRetrying(t *testing.T) {
	stored := model.SessionSummary{SessionID: "s", UserName: "u", UpToTurn: 4, Content: "当前摘要", DocumentIDs: []uint{7}}
	store := newFakeStore(stored, nil)
	scope := rebuildScope([]uint{7})
	scope.Retry = true

	manager := New(store, func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		t.Fatal("重试时不应生成摘要")
		return StructuredSummary{}, nil
	})
	defer manager.Close()

	result := manager.Refresh(context.Background(), "r6", scope, rebuildQuestion(), nil, 5, false)
	if result.Summary.Content != "当前摘要" {
		t.Fatalf("重试应返回原摘要，得到 %q", result.Summary.Content)
	}
	if store.prepares() != 0 || store.saves() != 0 {
		t.Fatalf("重试写入了摘要：prepare=%d save=%d", store.prepares(), store.saves())
	}
}

// M07–M10：重试按快照还原，排除已删除事项和不可用资料，保持原顺序。
func TestRestoreKeepsSnapshotItemsAndFiltersRemoved(t *testing.T) {
	store := newFakeStore(model.SessionSummary{}, nil)
	store.groupStates = map[string]string{"g-budget": "active", "g-style": "deleted"}
	store.groups = map[uint]string{20: "g-style"}
	manager := New(store, nil)
	defer manager.Close()

	snapshot := Snapshot{Version: SnapshotVersion, Items: []SnapshotItem{
		{MemoryID: 18, MemoryGroupID: "g-budget", Key: "预算", Kind: "decision", Content: "活动预算确定为3000元", SourceMessageID: 26},
		{MemoryID: 19, MemoryGroupID: "g-city", Key: "城市", Kind: "constraint", Content: "活动城市为杭州", DocumentIDs: []uint{9}},
		// 旧格式条目没有逻辑编号，按记忆编号换算后再判断删除状态。
		{MemoryID: 20, Key: "风格", Kind: "preference", Content: "回答保持简洁"},
	}}
	selection, err := manager.Restore(context.Background(), rebuildScope([]uint{7}), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(selection.Text, "3000") {
		t.Fatalf("快照事项没有还原：%q", selection.Text)
	}
	if strings.Contains(selection.Text, "杭州") {
		t.Fatalf("范围外资料的事项进入了上下文：%q", selection.Text)
	}
	if strings.Contains(selection.Text, "简洁") {
		t.Fatalf("已删除事项进入了上下文：%q", selection.Text)
	}
	if len(selection.Items) != 1 || selection.Items[0].Key != "预算" {
		t.Fatalf("还原条目 = %#v", selection.Items)
	}
}

// M14：删除预算后重新创建同名事项，旧快照不恢复已删除内容，也不带入新建事项。
func TestRestoreSkipsDeletedMemoryGroup(t *testing.T) {
	store := newFakeStore(model.SessionSummary{}, nil)
	store.groupStates = map[string]string{"g-old": "deleted", "g-new": "active"}
	manager := New(store, nil)
	defer manager.Close()

	snapshot := Snapshot{Version: SnapshotVersion, Items: []SnapshotItem{
		{MemoryID: 1, MemoryGroupID: "g-old", Key: "预算", Kind: "decision", Content: "活动预算确定为3000元"},
	}}
	selection, err := manager.Restore(context.Background(), rebuildScope(nil), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Text != "" || len(selection.Items) != 0 {
		t.Fatalf("已删除的逻辑事项不应恢复：%q", selection.Text)
	}
}

// M25：快照里的逻辑编号已经查不到当前状态时，不再注入模型。
func TestRestoreSkipsUnknownMemoryGroup(t *testing.T) {
	store := newFakeStore(model.SessionSummary{}, nil)
	store.groupStates = map[string]string{}
	manager := New(store, nil)
	defer manager.Close()

	snapshot := Snapshot{Version: SnapshotVersion, Items: []SnapshotItem{
		{MemoryID: 1, MemoryGroupID: "g-missing", Key: "预算", Kind: "decision", Content: "活动预算确定为3000元"},
	}}
	selection, err := manager.Restore(context.Background(), rebuildScope(nil), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Text != "" || len(selection.Items) != 0 {
		t.Fatalf("查不到状态的逻辑事项不应恢复：%q", selection.Text)
	}
}

// M11：旧记录没有快照时按兼容路径处理。
func TestDecodeSnapshotWithoutSnapshot(t *testing.T) {
	if _, present, err := DecodeSnapshot("", 0); err != nil || present {
		t.Fatalf("历史数据没有快照：present=%v err=%v", present, err)
	}
	if _, present, err := DecodeSnapshot("", SnapshotPending); err != nil || present {
		t.Fatalf("快照尚未建立：present=%v err=%v", present, err)
	}
	raw := Snapshot{Version: SnapshotVersion, Items: []SnapshotItem{{MemoryID: 1, MemoryGroupID: "g1", Key: "预算", Content: "3000"}}}.Encode()
	snapshot, present, err := DecodeSnapshot(raw, SnapshotVersion)
	if err != nil || !present || len(snapshot.Items) != 1 || snapshot.Items[0].Key != "预算" {
		t.Fatalf("快照往返失败：present=%v err=%v snapshot=%#v", present, err, snapshot)
	}
}

// M19：空快照表示该轮没有注入结构化记忆，损坏和未知版本不再注入记忆。
func TestDecodeSnapshotVersions(t *testing.T) {
	empty, present, err := DecodeSnapshot(Snapshot{Version: SnapshotVersion}.Encode(), SnapshotVersion)
	if err != nil || !present || len(empty.Items) != 0 {
		t.Fatalf("空快照解析失败：present=%v err=%v snapshot=%#v", present, err, empty)
	}
	legacy := Snapshot{Version: SnapshotVersion, Items: []SnapshotItem{{MemoryID: 1, Key: "预算", Content: "3000"}}}.Encode()
	if _, _, err := DecodeSnapshot(legacy, SnapshotLegacy); !errors.Is(err, ErrSnapshotVersion) {
		t.Fatalf("记录版本与内容版本不一致时应报错，得到 %v", err)
	}
	if _, _, err := DecodeSnapshot(legacy, 9); !errors.Is(err, ErrSnapshotVersion) {
		t.Fatalf("未知版本应报错，得到 %v", err)
	}
	if _, present, err := DecodeSnapshot("{\"version\":2}", SnapshotVersion); err != nil || !present {
		t.Fatalf("缺少 items 的版本 2 快照应按空处理：present=%v err=%v", present, err)
	}
	if _, _, err := DecodeSnapshot("not-json", SnapshotVersion); !errors.Is(err, ErrSnapshotCorrupt) {
		t.Fatalf("损坏快照应报错，得到 %v", err)
	}
}
