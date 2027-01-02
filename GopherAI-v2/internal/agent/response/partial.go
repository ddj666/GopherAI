package response

import (
	"GopherAI/internal/agent/tool"
	"regexp"
	"strings"
)

// Partial uses only explicitly exposed fields. Never stringify the tool
// payload: it also contains internal references and execution metadata.
func Partial(reg tool.Registry, results []tool.Result, verbatim bool) []string {
	var lines, extras []string
	seen := map[string]bool{}
	for _, v := range results {
		entry, ok := reg.Lookup(v.ToolName)
		if !ok || entry.Unavailable != "" || entry.Contract.Partial == nil || v.Status != "ok" || v.OriginStepID == "" {
			continue
		}
		first := true
		full := verbatim && entry.Verbatim
		for _, part := range entry.Contract.Partial(v) {
			if strings.TrimSpace(part) == "" {
				continue
			}
			text := privateHandle.ReplaceAllString(part, "[已隐藏]")
			if !full {
				chars := []rune(strings.TrimSpace(text))
				if len(chars) > 200 {
					text = string(chars[:199]) + "…"
				}
			}
			key := v.ToolName + "\x00" + text
			if seen[key] {
				continue
			}
			seen[key] = true
			// Reserve a slot for each independent result before spending the
			// remaining excerpt budget on additional matches of one search.
			if !first && len(extras) >= 2 {
				break
			}
			fence := excerptFence(text)
			block := entry.Contract.Label + "\n" + fence + "\n" + text + "\n" + fence
			if first {
				lines = append(lines, block)
				first = false
			} else {
				extras = append(extras, block)
			}
			if len(lines) == 3 {
				return lines
			}
		}
	}
	return append(lines, extras[:min(len(extras), 3-len(lines))]...)
}

// Choose a delimiter longer than any matching run in one linear scan.
func excerptFence(text string) string {
	n, width := 0, 3
	for _, c := range text {
		if c == '~' {
			n++
			width = max(width, n+1)
		} else {
			n = 0
		}
	}
	return strings.Repeat("~", width)
}

var privateHandle = regexp.MustCompile(`(?i)(?:https?://|data:image/|imageId\s*[:=]\s*)[^\s，。；）]+|\b[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\b`)
