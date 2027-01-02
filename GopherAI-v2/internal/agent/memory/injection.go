package memory

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// FailureInjectionEnv 指定摘要故障注入的开关文件路径。
// 未设置时故障注入不生效；设置后，文件存在期间摘要模型调用直接失败，删除文件即恢复。
const FailureInjectionEnv = "SUMMARY_FAILURE_FILE"

// WithFailureInjection 在开关文件存在时让摘要模型调用失败，用于验收失败记录和退避。
// 未配置路径或文件不存在时原样调用真实摘要器，默认不影响正常运行。
func WithFailureInjection(summarize Summarizer, path string) Summarizer {
	if strings.TrimSpace(path) == "" {
		return summarize
	}
	return func(ctx context.Context, previous string, history []*schema.Message, keys []string) (StructuredSummary, error) {
		if _, err := os.Stat(path); err == nil {
			log.Printf("summary failure injection active: %s", path)
			return StructuredSummary{}, fmt.Errorf("摘要故障注入：%s", path)
		}
		return summarize(ctx, previous, history, keys)
	}
}
