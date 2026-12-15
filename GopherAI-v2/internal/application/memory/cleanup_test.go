package memory

import (
	"context"
	"errors"
	"testing"

	"GopherAI/model"
)

// fakeCleanupStore 记录后台清理器的调用顺序。
type fakeCleanupStore struct {
	job       model.MemorySnapshotCleanupJob
	claimed   bool
	batches   int
	doneAfter int
	batchErr  error
	completed []model.MemorySnapshotCleanupJob
	failed    []string
}

func (f *fakeCleanupStore) ClaimCleanupJob(context.Context) (model.MemorySnapshotCleanupJob, bool, error) {
	if f.claimed {
		return model.MemorySnapshotCleanupJob{}, false, nil
	}
	f.claimed = true
	return f.job, true, nil
}

func (f *fakeCleanupStore) CleanupSnapshotBatch(context.Context, model.MemorySnapshotCleanupJob, int) (bool, error) {
	f.batches++
	if f.batchErr != nil {
		return false, f.batchErr
	}
	return f.batches >= f.doneAfter, nil
}

func (f *fakeCleanupStore) CompleteCleanupJob(_ context.Context, job model.MemorySnapshotCleanupJob) error {
	f.completed = append(f.completed, job)
	return nil
}

func (f *fakeCleanupStore) FailCleanupJob(_ context.Context, _ model.MemorySnapshotCleanupJob, reason string) error {
	f.failed = append(f.failed, reason)
	return nil
}

// M21：清理任务分批执行，全部批次完成后删除任务记录。
func TestCleanupWorkerCompletesJobAfterBatches(t *testing.T) {
	store := &fakeCleanupStore{job: model.MemorySnapshotCleanupJob{ID: 1, SessionID: "s", MemoryGroupID: "g"}, doneAfter: 3}
	worker := NewCleanupWorker(store)
	worker.runJob(context.Background(), store.job)
	if store.batches != 3 {
		t.Fatalf("处理批次 = %d, want 3", store.batches)
	}
	if len(store.completed) != 1 || len(store.failed) != 0 {
		t.Fatalf("任务结束状态 = completed %d, failed %d", len(store.completed), len(store.failed))
	}
}

// M28：本批失败时保留任务并记录原因，由数据层安排退避重试。
func TestCleanupWorkerKeepsJobOnBatchFailure(t *testing.T) {
	store := &fakeCleanupStore{job: model.MemorySnapshotCleanupJob{ID: 1}, batchErr: errors.New("snapshot corrupt")}
	worker := NewCleanupWorker(store)
	worker.runJob(context.Background(), store.job)
	if len(store.completed) != 0 {
		t.Fatal("失败的批次不应把任务当成已完成")
	}
	if len(store.failed) != 1 || store.failed[0] != "snapshot corrupt" {
		t.Fatalf("失败原因 = %#v", store.failed)
	}
}

// 删除记忆后唤醒后台清理，已有通知未消费时不重复排队。
func TestCleanupWorkerWakeDoesNotBlock(t *testing.T) {
	worker := NewCleanupWorker(&fakeCleanupStore{})
	worker.Wake()
	worker.Wake()
	if len(worker.wake) != 1 {
		t.Fatalf("待处理通知数 = %d, want 1", len(worker.wake))
	}
}
