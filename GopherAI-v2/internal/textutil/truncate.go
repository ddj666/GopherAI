package textutil

import (
	"strings"
	"unicode/utf8"
)

// TruncateRunes 截到 limit 个 rune；ellipsis 为真时截断后补省略号。
func TruncateRunes(text string, limit int, ellipsis bool) (string, bool) {
	if limit <= 0 || len(text) <= limit {
		return text, false
	}
	// 只扫描到首个被截断的字符，结果不持有长原文的底层存储。
	for end := range text {
		if limit > 0 {
			limit--
			continue
		}
		prefix := text[:end]
		if !utf8.ValidString(prefix) {
			prefix = string([]rune(prefix))
		}
		if ellipsis {
			return prefix + "…", true
		}
		return strings.Clone(prefix), true
	}
	return text, false
}
