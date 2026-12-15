package textutil

import "unicode/utf8"

// TruncateRunes 截到 limit 个 rune；ellipsis 为真时截断后补省略号。
func TruncateRunes(text string, limit int, ellipsis bool) (string, bool) {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	clipped := string([]rune(text)[:limit])
	if ellipsis {
		clipped += "…"
	}
	return clipped, true
}
