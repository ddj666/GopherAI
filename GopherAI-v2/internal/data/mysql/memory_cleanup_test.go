package mysql

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"GopherAI/internal/domain/memory"
	"GopherAI/model"

	"gorm.io/gorm"
)

// snapshotJSON 生成一条带指定事项的当前格式快照。
func snapshotJSON(items ...string) string {
	return fmt.Sprintf(`{"version":2,"items":[%s]}`, strings.Join(items, ","))
}

// legacySnapshot 生成一条只带记忆编号的旧格式快照。
func legacySnapshot(items ...string) string {
	return fmt.Sprintf(`{"version":1,"items":[%s]}`, strings.Join(items, ","))
}

// M21：清理任务执行到一半中断后，重新领取时从最后成功提交的位置继续。
func TestCleanupJobResumesAfterInterruption(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	const group = "g1"
	for i := 0; i < 250; i++ {
		insertTurn(t, db, fixture.owner, fixture.session, snapshotJSON(
			fmt.Sprintf(`{"memoryId":%d,"memoryGroupId":"g1","key":"预算","content":"预算3000元"}`, i+1)), 2)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return enqueueSnapshotCleanup(tx, fixture.owner, fixture.session, group)
	}); err != nil {
		t.Fatalf("创建清理任务失败：%v", err)
	}

	ctx := context.Background()
	store := NewMemoryStore(db)
	job, ok, err := store.ClaimCleanupJob(ctx)
	if err != nil || !ok {
		t.Fatalf("领取清理任务失败：ok=%v err=%v", ok, err)
	}
	done, err := store.CleanupSnapshotBatch(ctx, job, 100)
	if err != nil {
		t.Fatalf("清理第一批失败：%v", err)
	}
	if done {
		t.Fatal("第一批不应完成整个任务")
	}
	if remaining := countSnapshots(t, db, fixture.owner, group); remaining != 150 {
		t.Fatalf("第一批之后的剩余数量 = %d, want 150", remaining)
	}

	// 模拟执行期间服务退出：执行权过期后任务被重新领取。
	if err := db.Model(&model.MemorySnapshotCleanupJob{}).Where("id = ?", job.ID).
		UpdateColumn("lease_until", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("调整执行权失败：%v", err)
	}
	resumed, ok, err := store.ClaimCleanupJob(ctx)
	if err != nil || !ok {
		t.Fatalf("重新领取任务失败：ok=%v err=%v", ok, err)
	}
	if resumed.ID != job.ID {
		t.Fatalf("重新领取的任务 = %d, want %d", resumed.ID, job.ID)
	}
	for {
		done, err = store.CleanupSnapshotBatch(ctx, resumed, 100)
		if err != nil {
			t.Fatalf("继续清理失败：%v", err)
		}
		if done {
			break
		}
	}
	if err := store.CompleteCleanupJob(ctx, resumed); err != nil {
		t.Fatalf("结束清理任务失败：%v", err)
	}
	if remaining := countSnapshots(t, db, fixture.owner, group); remaining != 0 {
		t.Fatalf("清理完成后仍有 %d 条快照包含目标事项", remaining)
	}
	var jobs int64
	db.Model(&model.MemorySnapshotCleanupJob{}).Where("session_id = ?", fixture.session).Count(&jobs)
	if jobs != 0 {
		t.Fatalf("完成后仍有 %d 条清理任务记录", jobs)
	}
}

// M22：旧格式和当前格式的快照混合存在时，两个版本的目标内容都被清理。
func TestCleanupRemovesLegacyAndCurrentSnapshots(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	first := insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算3000元", "deleted", "g1")
	insertMemory(t, db, fixture.owner, fixture.session, "预算", "预算5000元", "deleted", "g1")
	keep := insertMemory(t, db, fixture.owner, fixture.session, "地点", "地点杭州", "active", "g2")
	legacy := insertTurn(t, db, fixture.owner, fixture.session, legacySnapshot(
		fmt.Sprintf(`{"memoryId":%d,"key":"预算","content":"预算3000元"}`, first.ID),
		fmt.Sprintf(`{"memoryId":%d,"key":"地点","content":"地点杭州"}`, keep.ID)), 1)
	current := insertTurn(t, db, fixture.owner, fixture.session, snapshotJSON(
		fmt.Sprintf(`{"memoryId":%d,"memoryGroupId":"g1","key":"预算","content":"预算3000元"}`, first.ID)), 2)

	store := NewMemoryStore(db)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return enqueueSnapshotCleanup(tx, fixture.owner, fixture.session, "g1")
	}); err != nil {
		t.Fatalf("创建清理任务失败：%v", err)
	}
	ctx := context.Background()
	job, ok, err := store.ClaimCleanupJob(ctx)
	if err != nil || !ok {
		t.Fatalf("领取清理任务失败：ok=%v err=%v", ok, err)
	}
	if _, err := store.CleanupSnapshotBatch(ctx, job, 100); err != nil {
		t.Fatalf("清理失败：%v", err)
	}

	var legacySaved, currentSaved model.ChatTurn
	db.Where("user_name = ? AND request_id = ?", fixture.owner, legacy.RequestID).Take(&legacySaved)
	db.Where("user_name = ? AND request_id = ?", fixture.owner, current.RequestID).Take(&currentSaved)
	if strings.Contains(legacySaved.MemorySnapshot, "预算") {
		t.Fatalf("旧格式快照没有清理：%s", legacySaved.MemorySnapshot)
	}
	if !strings.Contains(legacySaved.MemorySnapshot, "地点杭州") {
		t.Fatalf("旧格式快照里的其他事项被误删：%s", legacySaved.MemorySnapshot)
	}
	if strings.Contains(currentSaved.MemorySnapshot, "g1") {
		t.Fatalf("当前格式快照没有清理：%s", currentSaved.MemorySnapshot)
	}
}

// M29：快照里有多个事项时只移除目标事项，其他事项和原始顺序保持不变。
func TestCleanupKeepsOtherItemsAndOrder(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	turn := insertTurn(t, db, fixture.owner, fixture.session, snapshotJSON(
		`{"memoryId":1,"memoryGroupId":"g1","key":"预算","content":"预算3000元"}`,
		`{"memoryId":2,"memoryGroupId":"g2","key":"地点","content":"地点杭州"}`,
		`{"memoryId":3,"memoryGroupId":"g3","key":"语言","content":"语言Go"}`), 2)

	store := NewMemoryStore(db)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return enqueueSnapshotCleanup(tx, fixture.owner, fixture.session, "g1")
	}); err != nil {
		t.Fatalf("创建清理任务失败：%v", err)
	}
	ctx := context.Background()
	job, ok, err := store.ClaimCleanupJob(ctx)
	if err != nil || !ok {
		t.Fatalf("领取清理任务失败：ok=%v err=%v", ok, err)
	}
	if _, err := store.CleanupSnapshotBatch(ctx, job, 100); err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	var saved model.ChatTurn
	db.Where("user_name = ? AND request_id = ?", fixture.owner, turn.RequestID).Take(&saved)
	var payload struct {
		Items []struct {
			MemoryGroupID string `json:"memoryGroupId"`
			Key           string `json:"key"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(saved.MemorySnapshot), &payload); err != nil {
		t.Fatalf("清理结果不是合法 JSON：%v", err)
	}
	if len(payload.Items) != 2 {
		t.Fatalf("剩余条目 = %#v", payload.Items)
	}
	if payload.Items[0].Key != "地点" || payload.Items[1].Key != "语言" {
		t.Fatalf("剩余条目的顺序被改变：%#v", payload.Items)
	}
}

// M27：两个实例同时扫描时，同一个任务只会被一个实例领取。
func TestCleanupJobClaimedBySingleInstance(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return enqueueSnapshotCleanup(tx, fixture.owner, fixture.session, "g1")
	}); err != nil {
		t.Fatalf("创建清理任务失败：%v", err)
	}
	ctx := context.Background()
	results := make([]bool, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, ok, err := NewMemoryStore(db).ClaimCleanupJob(ctx)
		results[0] = ok && err == nil
	}()
	go func() {
		defer wg.Done()
		_, ok, err := NewMemoryStore(db).ClaimCleanupJob(ctx)
		results[1] = ok && err == nil
	}()
	wg.Wait()
	claimed := 0
	for _, ok := range results {
		if ok {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("领取次数 = %d, want 1", claimed)
	}
}

// M28：清理期间遇到损坏的快照时本批回滚，游标保持原位置，恢复后继续处理。
func TestCleanupBatchRollsBackOnCorruptSnapshot(t *testing.T) {
	db := openTestDB(t)
	fixture := newTestSession(t, db)
	corrupt := insertTurn(t, db, fixture.owner, fixture.session, "not-json", 2)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return enqueueSnapshotCleanup(tx, fixture.owner, fixture.session, "g1")
	}); err != nil {
		t.Fatalf("创建清理任务失败：%v", err)
	}
	ctx := context.Background()
	store := NewMemoryStore(db)
	job, ok, err := store.ClaimCleanupJob(ctx)
	if err != nil || !ok {
		t.Fatalf("领取清理任务失败：ok=%v err=%v", ok, err)
	}
	if _, err := store.CleanupSnapshotBatch(ctx, job, 100); err == nil {
		t.Fatal("损坏的快照应当让本批失败")
	}
	var current model.MemorySnapshotCleanupJob
	db.Where("id = ?", job.ID).Take(&current)
	if current.Cursor != 0 {
		t.Fatalf("失败后游标 = %d, want 0", current.Cursor)
	}
	if err := store.FailCleanupJob(ctx, job, "snapshot corrupt"); err != nil {
		t.Fatalf("记录失败原因出错：%v", err)
	}
	db.Where("id = ?", job.ID).Take(&current)
	if current.Status != memory.CleanupRetry || current.Attempts != 1 {
		t.Fatalf("失败后的任务状态 = %s, attempts = %d", current.Status, current.Attempts)
	}

	// 修复损坏的数据后重新领取，任务继续处理。
	if err := db.Model(&model.ChatTurn{}).Where("user_name = ? AND request_id = ?", fixture.owner, corrupt.RequestID).
		UpdateColumn("memory_snapshot", snapshotJSON(`{"memoryId":1,"memoryGroupId":"g1","key":"预算","content":"预算3000元"}`)).Error; err != nil {
		t.Fatalf("修复测试数据失败：%v", err)
	}
	db.Model(&model.MemorySnapshotCleanupJob{}).Where("id = ?", job.ID).
		UpdateColumns(map[string]any{"next_attempt_at": time.Now().Add(-time.Minute), "lease_until": nil})
	resumed, ok, err := store.ClaimCleanupJob(ctx)
	if err != nil || !ok {
		t.Fatalf("重新领取任务失败：ok=%v err=%v", ok, err)
	}
	if _, err := store.CleanupSnapshotBatch(ctx, resumed, 100); err != nil {
		t.Fatalf("恢复后清理失败：%v", err)
	}
	if remaining := countSnapshots(t, db, fixture.owner, "g1"); remaining != 0 {
		t.Fatalf("恢复后仍有 %d 条快照包含目标事项", remaining)
	}
}

// countSnapshots 统计仍然包含目标事项的快照数量。
func countSnapshots(t *testing.T, db *gorm.DB, owner, group string) int {
	t.Helper()
	var count int64
	db.Model(&model.ChatTurn{}).Where("user_name = ? AND memory_snapshot LIKE ?", owner, "%"+group+"%").
		Where("memory_snapshot_version IN ?", []int{memory.SnapshotLegacy, memory.SnapshotGroups}).Count(&count)
	return int(count)
}
