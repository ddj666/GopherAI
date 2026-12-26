package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	agentmemory "GopherAI/internal/agent/memory"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/storage"
	"GopherAI/model"
)

func (f *fakeTurnStore) MaintainTurn(context.Context, chat.Lease, bool) (bool, error) {
	return false, nil
}

func (f *fakeTurnStore) RequestStop(context.Context, string, string, string) error { return nil }

// fakeTurnStore 只记录快照写入，其余问答接口返回零值。
type fakeTurnStore struct {
	snapshot string
	version  int
	writes   int
	errs     []error
	// removed 是数据层核对会话记忆版本后返回的失效事项。
	removed  []string
	revision uint64
	groups   []string
}

func (f *fakeTurnStore) PrepareTurn(context.Context, string, PrepareTurnInput, *PreparedTurn, func(string, string) error) (model.ChatTurn, model.Message, bool, error) {
	return model.ChatTurn{}, model.Message{}, false, nil
}

func (f *fakeTurnStore) ReadProgress(context.Context, string, string) (model.ChatTurn, error) {
	return model.ChatTurn{}, nil
}

func (f *fakeTurnStore) ReadTurn(context.Context, string, string) (model.ChatTurn, error) {
	return model.ChatTurn{}, nil
}

func (f *fakeTurnStore) ReadTurnMessage(context.Context, uint) (model.Message, error) {
	return model.Message{}, nil
}

func (f *fakeTurnStore) ReadTurnSession(context.Context, string, string) (model.Session, error) {
	return model.Session{}, nil
}

func (f *fakeTurnStore) SaveReply(context.Context, string, string, chat.TurnStatus, *model.ChatTurn, *model.Session) error {
	return nil
}

func (f *fakeTurnStore) FailTurn(context.Context, *model.ChatTurn, string) error { return nil }

func (f *fakeTurnStore) CheckTurnMemory(_ context.Context, _ *model.ChatTurn, revision uint64, groups []string) ([]string, error) {
	f.revision, f.groups = revision, groups
	return f.removed, nil
}

func (f *fakeTurnStore) SaveTurnMemorySnapshot(_ context.Context, _ *model.ChatTurn, snapshot string, version int, revision uint64, groups []string) ([]string, error) {
	f.writes++
	f.revision, f.groups = revision, groups
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		if err != nil {
			return nil, err
		}
	}
	f.snapshot, f.version = snapshot, version
	return f.removed, nil
}

// M12：首轮回答前写入记忆快照，停止或失败后仍可复用。
func TestSaveMemorySnapshotWritesSelection(t *testing.T) {
	store := &fakeTurnStore{}
	service := &Service{store: store}
	turn := &model.ChatTurn{UserName: "u", RequestID: "r", ExecutionID: "e"}
	selection := agentmemory.Selection{
		Text: "- 预算：活动预算确定为3000元\n",
		Items: []agentmemory.SnapshotItem{
			{MemoryID: 18, MemoryGroupID: "g-budget", Key: "预算", Kind: "decision", Content: "活动预算确定为3000元", SourceMessageID: 26},
		},
	}

	if _, err := service.saveMemorySnapshot(context.Background(), turn, selection); err != nil {
		t.Fatalf("保存快照失败：%v", err)
	}

	if store.writes != 1 {
		t.Fatalf("快照写入次数 = %d, want 1", store.writes)
	}
	if store.version != agentmemory.SnapshotVersion {
		t.Fatalf("快照版本 = %d, want %d", store.version, agentmemory.SnapshotVersion)
	}
	var decoded struct {
		Version int                        `json:"version"`
		Items   []agentmemory.SnapshotItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(store.snapshot), &decoded); err != nil {
		t.Fatalf("快照不是合法 JSON：%v", err)
	}
	if decoded.Version != agentmemory.SnapshotVersion || len(decoded.Items) != 1 || decoded.Items[0].Key != "预算" {
		t.Fatalf("快照内容 = %#v", decoded)
	}
	if decoded.Items[0].MemoryGroupID != "g-budget" {
		t.Fatalf("快照缺少逻辑编号：%#v", decoded.Items[0])
	}
}

// M19：没有注入记忆时也写入版本 2 的空快照，表示该轮没有使用结构化记忆。
func TestSaveMemorySnapshotWritesEmptySelection(t *testing.T) {
	store := &fakeTurnStore{}
	service := &Service{store: store}
	if _, err := service.saveMemorySnapshot(context.Background(), &model.ChatTurn{RequestID: "r"}, agentmemory.Selection{}); err != nil {
		t.Fatalf("保存空快照失败：%v", err)
	}
	if store.writes != 1 {
		t.Fatalf("空快照写入次数 = %d, want 1", store.writes)
	}
	if store.version != agentmemory.SnapshotVersion {
		t.Fatalf("空快照版本 = %d, want %d", store.version, agentmemory.SnapshotVersion)
	}
	var decoded struct {
		Version int                        `json:"version"`
		Items   []agentmemory.SnapshotItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(store.snapshot), &decoded); err != nil {
		t.Fatalf("空快照不是合法 JSON：%v", err)
	}
	if decoded.Version != agentmemory.SnapshotVersion || len(decoded.Items) != 0 {
		t.Fatalf("空快照内容 = %#v", decoded)
	}
}

// M16：临时数据库错误补试一次后成功，本轮继续回答。
func TestSaveMemorySnapshotRetriesTransientError(t *testing.T) {
	store := &fakeTurnStore{errs: []error{fmt.Errorf("%w: lock wait timeout", storage.ErrTemporary)}}
	service := &Service{store: store}
	if _, err := service.saveMemorySnapshot(context.Background(), &model.ChatTurn{RequestID: "r"}, agentmemory.Selection{}); err != nil {
		t.Fatalf("补试后应成功：%v", err)
	}
	if store.writes != 2 {
		t.Fatalf("写入次数 = %d, want 2", store.writes)
	}
	if store.snapshot == "" {
		t.Fatal("补试成功后没有记录快照")
	}
}

// M16：持续失败时返回错误，由调用方结束本轮，不发起正式模型调用。
func TestSaveMemorySnapshotReturnsPermanentError(t *testing.T) {
	store := &fakeTurnStore{errs: []error{errors.New("boom"), errors.New("boom")}}
	service := &Service{store: store}
	_, err := service.saveMemorySnapshot(context.Background(), &model.ChatTurn{RequestID: "r"}, agentmemory.Selection{})
	if err == nil {
		t.Fatal("持续失败应返回错误")
	}
	if store.writes != 1 {
		t.Fatalf("非临时错误不应补试，写入 %d 次", store.writes)
	}
}

// M26：保存快照时发现事项已被删除，快照和返回值都不再包含该事项。
func TestSaveMemorySnapshotDropsRemovedGroups(t *testing.T) {
	store := &fakeTurnStore{removed: []string{"g-budget"}}
	service := &Service{store: store}
	selection := agentmemory.Selection{
		Text:     "- 预算：活动预算确定为3000元\n",
		Revision: 7,
		Items:    []agentmemory.SnapshotItem{{MemoryID: 18, MemoryGroupID: "g-budget", Key: "预算", Kind: "decision", Content: "活动预算确定为3000元"}},
	}

	result, err := service.saveMemorySnapshot(context.Background(), &model.ChatTurn{RequestID: "r"}, selection)
	if err != nil {
		t.Fatalf("保存快照失败：%v", err)
	}
	if len(result.Items) != 0 || result.Text != "" {
		t.Fatalf("已删除的事项没有从记忆里移除：%#v", result)
	}
	if store.revision != 7 || len(store.groups) != 1 || store.groups[0] != "g-budget" {
		t.Fatalf("保存快照没有带上版本和事项：revision=%d groups=%#v", store.revision, store.groups)
	}
}

// D13：用户取消或请求超时时不再补试，本轮按失败处理。
func TestSaveMemorySnapshotDoesNotRetryCancelOrTimeout(t *testing.T) {
	for name, cause := range map[string]error{"取消": context.Canceled, "超时": context.DeadlineExceeded} {
		store := &fakeTurnStore{errs: []error{cause, cause}}
		service := &Service{store: store}
		if _, err := service.saveMemorySnapshot(context.Background(), &model.ChatTurn{RequestID: "r"}, agentmemory.Selection{}); err == nil {
			t.Fatalf("%s应返回错误", name)
		}
		if store.writes != 1 {
			t.Fatalf("%s后不应补试，写入 %d 次", name, store.writes)
		}
	}
}

func TestRetryFiltersMemoryWithoutWriting(t *testing.T) {
	store := &fakeTurnStore{removed: []string{"A"}}
	service := &Service{store: store}
	selection := agentmemory.Selection{Text: "旧", Items: []agentmemory.SnapshotItem{{MemoryGroupID: "A", Content: "旧"}}}
	got, err := service.prepareMemory(context.Background(), &model.ChatTurn{}, selection, false)
	if err != nil || got.Text != "" || len(got.Items) != 0 || store.writes != 0 || len(store.groups) != 1 {
		t.Fatal(got, err)
	}
}
