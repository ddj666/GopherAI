package document

import (
	"strconv"
	"strings"
)

const MaxDocuments = 20

func ParseID(value string) (uint, bool) {
	id, err := strconv.ParseUint(value, 10, strconv.IntSize)
	return uint(id), err == nil && id > 0 && strconv.FormatUint(id, 10) == value
}

// AsksForComparison keeps source selection and the final comparison in sync.
func AsksForComparison(question string) bool {
	for _, cue := range []string{"对比", "是否一致", "是否相同", "是否一样", "相同吗", "一致吗", "一样吗", "有何不同", "有什么区别", "比较一下"} {
		if strings.Contains(question, cue) {
			return true
		}
	}
	// “比较关心”里的“比较”表示程度，不表示需要逐份核对。
	return strings.HasPrefix(strings.TrimSpace(question), "比较") || strings.Contains(question, "请比较") ||
		strings.Contains(question, "帮我比较") || strings.Contains(question, "比较两份")
}
