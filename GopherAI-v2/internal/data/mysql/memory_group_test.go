package mysql

import (
	"context"
	"encoding/json"
	"testing"

	"GopherAI/model"
)

// M20：迁移执行到一半中断后重新启动，同一生命周期仍然使用同一个编号，
// 删除之后重新出现的同名事项使用新的编号。
func TestBackfillMemoryGroupsResumesAndKeepsLifecycle(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	// 模拟旧迁移执行到一半：只有第一条记录有编号，其余记录还没有。
	first := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算3000元", "superseded", "g-existing")
	second := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算5000元", "superseded", "")
	deleted := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算5000元", "deleted", "")
	recreated := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算8000元", "active", "")

	if err := BackfillMemoryGroups(context.Background(), db); err != nil {
		t.Fatalf("迁移失败：%v", err)
	}
	groups := map[uint]string{}
	var rows []model.SessionMemory
	if err := db.Where("session_id = ? AND user_name = ?", fixture.session, fixture.owner).Find(&rows).Error; err != nil {
		t.Fatalf("读取迁移结果失败：%v", err)
	}
	for _, row := range rows {
		groups[row.ID] = row.MemoryGroupID
		if row.MemoryGroupID == "" {
			t.Fatalf("记录 %d 仍然没有逻辑编号", row.ID)
		}
	}
	if groups[second.ID] != groups[first.ID] || groups[deleted.ID] != groups[first.ID] {
		t.Fatalf("同一生命周期的编号不一致：%#v", groups)
	}
	if groups[recreated.ID] == groups[first.ID] {
		t.Fatalf("删除后重建的事项复用了旧编号：%q", groups[recreated.ID])
	}
}

// M23：迁移重复执行不会改变已经正确的数据。
func TestBackfillMemoryGroupsIsRepeatable(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算3000元", "superseded", "")
	insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算5000元", "active", "")

	ctx := context.Background()
	if err := BackfillMemoryGroups(ctx, db); err != nil {
		t.Fatalf("首次迁移失败：%v", err)
	}
	var before []model.SessionMemory
	db.Where("session_id = ? AND user_name = ?", fixture.session, fixture.owner).Order("id ASC").Find(&before)
	if err := BackfillMemoryGroups(ctx, db); err != nil {
		t.Fatalf("重复迁移失败：%v", err)
	}
	var after []model.SessionMemory
	db.Where("session_id = ? AND user_name = ?", fixture.session, fixture.owner).Order("id ASC").Find(&after)
	if len(before) != len(after) {
		t.Fatalf("记录数量发生变化：%d → %d", len(before), len(after))
	}
	for i := range before {
		if before[i].ID != after[i].ID || before[i].MemoryGroupID != after[i].MemoryGroupID {
			t.Fatalf("重复迁移改动了数据：%#v → %#v", before[i], after[i])
		}
	}
}

// M24：同一生命周期出现多个编号时，修复命令保留当前有效记录的编号，
// 并同步改写历史快照里的旧编号。
func TestRepairMemoryGroupsFixesConflictAndSnapshot(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	old := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算3000元", "superseded", "g-old")
	current := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算5000元", "active", "g-new")
	turn := insertTurn(t, db, fixture.owner, fixture.session, `{"version":2,"items":[{"memoryId":1,"memoryGroupId":"g-old","key":"预算","content":"预算3000元"}]}`, 2)

	report, err := CheckMemoryGroups(context.Background(), db)
	if err != nil {
		t.Fatalf("检查失败：%v", err)
	}
	if report.ConflictGroups == 0 {
		t.Fatalf("没有识别出编号冲突：%#v", report)
	}
	if report.SnapshotRows == 0 {
		t.Fatalf("没有统计到需要改写的快照：%#v", report)
	}

	if _, err := RepairMemoryGroups(context.Background(), db); err != nil {
		t.Fatalf("修复失败：%v", err)
	}
	var rows []model.SessionMemory
	db.Where("session_id = ? AND user_name = ?", fixture.session, fixture.owner).Order("id ASC").Find(&rows)
	for _, row := range rows {
		if row.MemoryGroupID != "g-new" {
			t.Fatalf("记录 %d 的编号 = %q, want g-new", row.ID, row.MemoryGroupID)
		}
	}
	if old.ID == 0 || current.ID == 0 {
		t.Fatal("测试数据缺失")
	}
	var saved model.ChatTurn
	if err := db.Where("user_name = ? AND request_id = ?", fixture.owner, turn.RequestID).Take(&saved).Error; err != nil {
		t.Fatalf("读取快照失败：%v", err)
	}
	var payload struct {
		Items []struct {
			MemoryGroupID string `json:"memoryGroupId"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(saved.MemorySnapshot), &payload); err != nil {
		t.Fatalf("快照不是合法 JSON：%v", err)
	}
	if len(payload.Items) != 1 || payload.Items[0].MemoryGroupID != "g-new" {
		t.Fatalf("快照里的编号没有同步改写：%#v", payload.Items)
	}
}

func TestCleanupBlocksMemoryRemap(t *testing.T) {
	db := openTestDB(t)
	f := newTestSession(t, db)
	old := insertMemory(t, db, f.owner, f.session, "预算", "旧", "superseded", "A")
	insertMemory(t, db, f.owner, f.session, "预算", "新", "active", "B")
	raw := `{"version":2,"items":[{"memoryGroupId":"A","key":"预算","content":"旧"}]}`
	turn := insertTurn(t, db, f.owner, f.session, raw, 2)
	if err := enqueueSnapshotCleanup(db, f.owner, f.session, "A"); err != nil {
		t.Fatal(err)
	}
	var report MemoryGroupReport
	if err := repairSessionMemoryGroups(context.Background(), db, f.owner, f.session, true, &report); err != nil {
		t.Fatal(err)
	}
	if report.Unresolved != 1 || report.RemappedGroups != 0 {
		t.Fatal(report)
	}
	var saved model.ChatTurn
	var row model.SessionMemory
	if db.Where("request_id = ?", turn.RequestID).Take(&saved).Error != nil || saved.MemorySnapshot != raw || db.First(&row, old.ID).Error != nil || row.MemoryGroupID != "A" {
		t.Fatal("清理目标被改写")
	}
}
