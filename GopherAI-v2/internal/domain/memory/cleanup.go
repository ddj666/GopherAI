package memory

import "time"

// 快照清理任务状态：清理完成后删除任务记录。
const (
	CleanupPending = "pending"
	CleanupRunning = "running"
	CleanupRetry   = "retry"
)

const (
	cleanupRetryBase = 30 * time.Second
	cleanupRetryMax  = 30 * time.Minute
)

// CleanupBackoff 返回连续失败后下一次允许执行任务的时间间隔：
// 第 1 次 30 秒，之后每次翻倍，最长 30 分钟。
func CleanupBackoff(attempts int) time.Duration {
	if attempts <= 1 {
		return cleanupRetryBase
	}
	backoff := cleanupRetryBase
	for i := 1; i < attempts && backoff < cleanupRetryMax; i++ {
		backoff *= 2
	}
	if backoff > cleanupRetryMax {
		backoff = cleanupRetryMax
	}
	return backoff
}
