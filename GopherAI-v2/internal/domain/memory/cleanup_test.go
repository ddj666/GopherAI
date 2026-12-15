package memory

import (
	"testing"
	"time"
)

// 清理失败后的重试间隔逐步延长，并封顶在 30 分钟。
func TestCleanupBackoffGrowsAndCaps(t *testing.T) {
	want := []time.Duration{
		30 * time.Second,
		time.Minute,
		2 * time.Minute,
		4 * time.Minute,
		8 * time.Minute,
		16 * time.Minute,
		30 * time.Minute,
		30 * time.Minute,
	}
	for i, expected := range want {
		if got := CleanupBackoff(i + 1); got != expected {
			t.Fatalf("第 %d 次失败的间隔 = %s, want %s", i+1, got, expected)
		}
	}
	if got := CleanupBackoff(0); got != 30*time.Second {
		t.Fatalf("未记录失败时的间隔 = %s, want 30s", got)
	}
}
