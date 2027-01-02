package memory

import (
	"context"
	"log"
	"time"

	"GopherAI/model"
)

// CleanupStore 是后台快照清理任务的数据接口，由数据层实现。
type CleanupStore interface {
	ClaimCleanupJob(context.Context) (model.MemorySnapshotCleanupJob, bool, error)
	CleanupSnapshotBatch(context.Context, model.MemorySnapshotCleanupJob, int) (bool, error)
	CompleteCleanupJob(context.Context, model.MemorySnapshotCleanupJob) error
	FailCleanupJob(context.Context, model.MemorySnapshotCleanupJob, string) error
}

// 后台清理的首版参数：单线程、低频扫描、分批提交进度，避免影响正常聊天。
const (
	cleanupScanInterval = 30 * time.Second
	cleanupBatchSize    = 100
	cleanupBatchTimeout = 10 * time.Second
	cleanupSaveTimeout  = 5 * time.Second
)

// CleanupWorker 在后台把已删除的记忆从历史快照里逐步清理。
// 任务以数据库为准，Channel 只在用户删除后立即唤醒，不承担可靠性：
// 服务重启时未完成的任务会按执行权和游标继续。
type CleanupWorker struct {
	store CleanupStore
	wake  chan struct{}
}

func NewCleanupWorker(store CleanupStore) *CleanupWorker {
	return &CleanupWorker{store: store, wake: make(chan struct{}, 1)}
}

// Wake 通知后台尽快处理新任务；已有通知未消费时不重复排队。
func (w *CleanupWorker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run 持续处理清理任务，直到上下文取消。
func (w *CleanupWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(cleanupScanInterval)
	defer ticker.Stop()
	for {
		if err := w.drain(ctx); err != nil && ctx.Err() == nil {
			log.Printf("memory snapshot cleanup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-ticker.C:
		}
	}
}

// drain 连续领取任务，直到当前没有到期任务。
func (w *CleanupWorker) drain(ctx context.Context) error {
	for {
		job, ok, err := w.store.ClaimCleanupJob(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		w.runJob(ctx, job)
		if ctx.Err() != nil {
			return nil
		}
	}
}

// runJob 分批清理一个任务：每批提交一次进度，全部完成后删除任务记录。
// 失败时记录脱敏原因并交给数据层按退避时间重新调度；服务退出时保留任务不动。
func (w *CleanupWorker) runJob(ctx context.Context, job model.MemorySnapshotCleanupJob) {
	for {
		batchCtx, cancel := context.WithTimeout(ctx, cleanupBatchTimeout)
		done, err := w.store.CleanupSnapshotBatch(batchCtx, job, cleanupBatchSize)
		cancel()
		if err == nil && !done {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupSaveTimeout)
			if failErr := w.store.FailCleanupJob(saveCtx, job, err.Error()); failErr != nil {
				log.Printf("memory snapshot cleanup session=%s group=%s retry: %v", job.SessionID, job.MemoryGroupID, failErr)
			}
			saveCancel()
			return
		}
		saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupSaveTimeout)
		if completeErr := w.store.CompleteCleanupJob(saveCtx, job); completeErr != nil {
			log.Printf("memory snapshot cleanup session=%s group=%s complete: %v", job.SessionID, job.MemoryGroupID, completeErr)
		}
		saveCancel()
		return
	}
}
