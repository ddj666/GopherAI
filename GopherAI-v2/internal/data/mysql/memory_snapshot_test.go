package mysql

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"GopherAI/internal/agent/history"
	agentmemory "GopherAI/internal/agent/memory"
	memorypolicy "GopherAI/internal/domain/memory"
	"GopherAI/model"
)

// M26：问答正在保存快照时用户删除了记忆，写入前核对会话记忆版本，
// 已删除的事项不写回快照，也不进入本轮上下文。
func TestSaveTurnMemorySnapshotDropsDeletedGroup(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	ctx := context.Background()
	store := NewMemoryStore(db)

	saved, err := store.Save(ctx, fixture.owner, fixture.session, 0, memorypolicy.Input{
		Key: "预算", Kind: "decision", Content: "活动预算确定为3000元",
	})
	if err != nil {
		t.Fatalf("新增记忆失败：%v", err)
	}
	revision := sessionRevision(t, db, fixture.owner, fixture.session)
	snapshot := fmt.Sprintf(
		`{"version":2,"items":[{"memoryId":%d,"memoryGroupId":"%s","key":"预算","content":"活动预算确定为3000元"}]}`,
		saved.ID, saved.MemoryGroupID)
	turn := insertProcessingTurn(t, db, fixture.owner, fixture.session)

	if err := store.Delete(ctx, fixture.owner, fixture.session, saved.ID); err != nil {
		t.Fatalf("删除记忆失败：%v", err)
	}
	removed, err := NewChatStore(db).SaveTurnMemorySnapshot(ctx, &turn, snapshot, memorypolicy.SnapshotGroups, revision, []string{saved.MemoryGroupID})
	if err != nil {
		t.Fatalf("保存快照失败：%v", err)
	}
	if len(removed) != 1 || removed[0] != saved.MemoryGroupID {
		t.Fatalf("失效事项 = %#v, want %s", removed, saved.MemoryGroupID)
	}
	var stored model.ChatTurn
	if err := db.Where("user_name = ? AND request_id = ?", fixture.owner, turn.RequestID).Take(&stored).Error; err != nil {
		t.Fatalf("读取快照失败：%v", err)
	}
	if strings.Contains(stored.MemorySnapshot, saved.MemoryGroupID) {
		t.Fatalf("已删除的事项仍然写在快照里：%s", stored.MemorySnapshot)
	}
}

// D14：快照第一次已经写入但响应异常时，再次写入相同内容按成功处理。
func TestSaveTurnMemorySnapshotAcceptsRepeatedWrite(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	ctx := context.Background()
	revision := sessionRevision(t, db, fixture.owner, fixture.session)
	snapshot := `{"version":2,"items":[{"memoryId":1,"memoryGroupId":"g1","key":"预算","content":"活动预算确定为3000元"}]}`
	turn := insertProcessingTurn(t, db, fixture.owner, fixture.session)
	store := NewChatStore(db)

	if _, err := store.SaveTurnMemorySnapshot(ctx, &turn, snapshot, memorypolicy.SnapshotGroups, revision, nil); err != nil {
		t.Fatalf("首次写入失败：%v", err)
	}
	removed, err := store.SaveTurnMemorySnapshot(ctx, &turn, snapshot, memorypolicy.SnapshotGroups, revision, nil)
	if err != nil {
		t.Fatalf("重复写入应按成功处理：%v", err)
	}
	if len(removed) != 0 {
		t.Fatalf("重复写入不应报告失效事项：%#v", removed)
	}
	var stored model.ChatTurn
	if err := db.Where("user_name = ? AND request_id = ?", fixture.owner, turn.RequestID).Take(&stored).Error; err != nil {
		t.Fatalf("读取快照失败：%v", err)
	}
	if stored.MemorySnapshot != snapshot {
		t.Fatalf("快照内容被改写：%s", stored.MemorySnapshot)
	}
}

func TestAutomaticMemoryDeletionBeforeGeneration(t *testing.T) {
	for _, retry := range []bool{false, true} {
		t.Run(fmt.Sprintf("retry=%t", retry), func(t *testing.T) {
			db := openTestDB(t)
			f := newTestSession(t, db)
			ctx := context.Background()
			summary := model.SessionSummary{UserName: f.owner, SessionID: f.session, UpToTurn: 1}
			input := memorypolicy.Input{Key: "框架", Content: "使用React", Kind: "decision", SourceMessageID: 1}
			if err := SaveStructuredSummary(db, summary, memorypolicy.Version{}, []memorypolicy.Input{input}, memorypolicy.SummaryRebuild); err != nil {
				t.Fatal(err)
			}
			var row model.SessionMemory
			if err := db.Where("session_id = ?", f.session).Take(&row).Error; err != nil {
				t.Fatal(err)
			}
			groups := []string{row.MemoryGroupID}
			raw := fmt.Sprintf(`{"version":2,"items":[{"memoryId":%d,"memoryGroupId":"%s","key":"框架","content":"使用React"}]}`, row.ID, row.MemoryGroupID)
			turn := insertProcessingTurn(t, db, f.owner, f.session)
			store := NewChatStore(db)
			if retry {
				if _, err := store.SaveTurnMemorySnapshot(ctx, &turn, raw, 2, 0, groups); err != nil {
					t.Fatal(err)
				}
			}
			states, rev, err := MemoryGroupStates(ctx, db, f.owner, f.session, groups)
			if err != nil || rev != 0 || states[groups[0]] != memorypolicy.StatusActive {
				t.Fatal(states, rev, err)
			}
			if err := NewMemoryStore(db).Delete(ctx, f.owner, f.session, row.ID); err != nil {
				t.Fatal(err)
			}
			var removed []string
			if retry {
				removed, err = store.CheckTurnMemory(ctx, &turn, rev, groups)
			} else {
				removed, err = store.SaveTurnMemorySnapshot(ctx, &turn, raw, 2, rev, groups)
			}
			if err != nil || len(removed) != 1 || removed[0] != groups[0] {
				t.Fatal(removed, err)
			}
			var saved model.ChatTurn
			if err := db.Where("request_id = ?", turn.RequestID).Take(&saved).Error; err != nil {
				t.Fatal(err)
			}
			if retry && saved.MemorySnapshot != raw || !retry && (saved.MemorySnapshot == "" || strings.Contains(saved.MemorySnapshot, groups[0])) {
				t.Fatal(saved.MemorySnapshot)
			}
		})
	}
}

func TestMissingMemoryGroupExcludedFromPromptAndSnapshot(t *testing.T) {
	db := openTestDB(t)
	f := newTestSession(t, db)
	ctx := context.Background()
	valid := insertMemory(t, db, f.owner, f.session, "前端", "使用 React", "active", "A")
	missing := insertMemory(t, db, f.owner, f.session, "数据库", "使用 MySQL", "active", "")
	turn := insertProcessingTurn(t, db, f.owner, f.session)
	scope := history.Scope{UserName: f.owner, SessionID: f.session}
	question := model.Message{ID: turn.UserMessageID, SessionID: f.session, Content: "我的项目使用了哪些技术？"}
	got, err := agentmemory.New(NewPromptStore(db), nil).Select(ctx, scope, question)
	if err != nil || len(got.Items) != 1 || got.Items[0].MemoryID != valid.ID || !strings.Contains(got.Text, "React") || strings.Contains(got.Text, "MySQL") {
		t.Fatal(got, err)
	}
	if _, err := NewChatStore(db).SaveTurnMemorySnapshot(ctx, &turn, got.Snapshot().Encode(), agentmemory.SnapshotVersion, got.Revision, got.Groups()); err != nil {
		t.Fatal(err)
	}
	var saved model.ChatTurn
	if err := db.Where("request_id = ?", turn.RequestID).Take(&saved).Error; err != nil {
		t.Fatal(err)
	}
	snap, ok, err := agentmemory.DecodeSnapshot(saved.MemorySnapshot, saved.MemorySnapshotVersion)
	if err != nil || !ok || len(snap.Items) != 1 || snap.Items[0].MemoryID != valid.ID || strings.Contains(saved.MemorySnapshot, "MySQL") {
		t.Fatal(saved.MemorySnapshot, err)
	}
	rows, err := NewMemoryStore(db).List(ctx, f.owner, f.session)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	var original model.SessionMemory
	if err := db.First(&original, missing.ID).Error; err != nil || original.Content != missing.Content || original.MemoryGroupID != "" {
		t.Fatal(original, err)
	}
	for table, want := range map[any]int64{&model.SessionMemory{}: 2, &model.MemorySnapshotCleanupJob{}: 0} {
		var n int64
		if err := db.Model(table).Where("session_id = ? AND user_name = ?", f.session, f.owner).Count(&n).Error; err != nil || n != want {
			t.Fatalf("%T count=%d want=%d err=%v", table, n, want, err)
		}
	}
}
