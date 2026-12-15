package memory

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// 故障注入默认关闭；开关文件存在时摘要调用失败，删除文件后恢复。
func TestWithFailureInjection(t *testing.T) {
	calls := 0
	real := func(context.Context, string, []*schema.Message, []string) (StructuredSummary, error) {
		calls++
		return StructuredSummary{Summary: "ok"}, nil
	}
	if _, err := WithFailureInjection(real, "  ")(context.Background(), "", nil, nil); err != nil || calls != 1 {
		t.Fatalf("未配置路径时应直接调用摘要器：calls=%d err=%v", calls, err)
	}
	path := filepath.Join(t.TempDir(), "summary-fail")
	injected := WithFailureInjection(real, path)
	if _, err := injected(context.Background(), "", nil, nil); err != nil || calls != 2 {
		t.Fatalf("开关文件不存在时不应注入：calls=%d err=%v", calls, err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := injected(context.Background(), "", nil, nil); err == nil {
		t.Fatal("开关文件存在时应返回错误")
	}
	if calls != 2 {
		t.Fatalf("注入时不应调用真实摘要器，calls=%d", calls)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := injected(context.Background(), "", nil, nil); err != nil || calls != 3 {
		t.Fatalf("删除开关文件后应恢复：calls=%d err=%v", calls, err)
	}
}
