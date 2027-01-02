package citation

import "strings"

// Ignore presentation only at field boundaries. Never modify the answer,
// cross a newline or treat arbitrary emphasis as evidence of a serial number.
func legacyLiteralField(prefix string) bool {
	const format = " \t*_"
	p := strings.TrimRight(contextSuffix(prefix), format)
	if strings.HasSuffix(p, "：") || strings.HasSuffix(p, ":") {
		p = strings.TrimRight(strings.TrimSuffix(strings.TrimSuffix(p, "："), ":"), format)
	}
	p = strings.TrimSuffix(strings.TrimSuffix(p, "为"), "是")
	p = strings.TrimSuffix(p, "原文")
	p = strings.TrimRight(p, format)
	// Only a small, fixed vocabulary can qualify a round identifier.
	for _, field := range []string{"型号", "车次", "编号", "代码", "代号", "序列号", "班次", "航班号", "编码"} {
		if strings.HasSuffix(p, field) {
			return true
		}
	}
	return false
}
