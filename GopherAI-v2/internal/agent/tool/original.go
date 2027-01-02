package tool

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

const OriginalPayloadLimit = 12000
const originalRunes = 4000

// TextRange counts Unicode code points in the permission-filtered text, including its title.
type TextRange struct {
	TurnID     string `json:"turnId"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Truncated  bool   `json:"truncated"`
	NextOffset int    `json:"nextOffset,omitempty"`
}

// EncodeOriginal is only used for internal model input. Preserve all original newlines.
func EncodeOriginal(r Result) (string, bool) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return "", false
	}
	s := strings.TrimSuffix(b.String(), "\n")
	return s, utf8.RuneCountInString(s) <= OriginalPayloadLimit
}

func OriginalPage(id uint, text string, start int) Result {
	return OriginalPageWithImage(id, text, start, "")
}

// Only trusted message metadata can supply a resource handle. Include it
// before measuring the encoded page so text offsets stay contiguous.
func OriginalPageWithImage(id uint, text string, start int, imageID string) Result {
	total := utf8.RuneCountInString(text)
	if start < 0 || start >= total {
		return Result{Status: "invalid", Message: "原文起始位置无效。"}
	}
	for i := 0; i < start; i++ {
		_, size := utf8.DecodeRuneInString(text)
		text = text[size:]
	}
	n := min(total-start, originalRunes)
	span := make([]rune, 0, n)
	for _, r := range text {
		span = append(span, r)
		if len(span) == n {
			break
		}
	}
	page := func(size int) Result {
		end := start + size
		pos := &TextRange{TurnID: "T" + strconv.FormatUint(uint64(id), 10), Start: start, End: end, Truncated: end < total}
		if pos.Truncated {
			pos.NextOffset = end
		}
		result := Result{Status: "ok", TextRange: pos, Data: []string{string(span[:size])}}
		if imageID != "" {
			result.Outputs = map[string]string{"imageId": imageID}
		}
		return result
	}
	// Check the full page first: the final page omits nextOffset.
	full := page(n)
	if _, ok := EncodeOriginal(full); ok {
		return full
	}
	lo, hi := 0, n
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if _, ok := EncodeOriginal(page(mid)); ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return Result{Status: "limit", Message: "工具预算不足，无法读取原文。"}
	}
	return page(lo)
}
