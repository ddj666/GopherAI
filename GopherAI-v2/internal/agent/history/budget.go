package history

import "GopherAI/model"

const WindowTurns = 8
const ScanRows = 400
const TokenBudget = 32000

// imageTokenEstimate 是单张图进上下文时预留的 token 估算。
// 图片进模型前最长边 1568，视觉模型一般按 1,000–3,000 token 计，取中值。
const imageTokenEstimate = 1500

// EstimateTokens 粗估 token 数。项目没有 tokenizer，按字符类别近似：
// CJK 字符约 1 token/字，ASCII 约 4 字符/token，其他约 2 字符/token。
// 这样英文不再按字符数高估，中文与原来的字符估算基本一致。
func EstimateTokens(text string) int {
	units := 0
	for _, r := range text {
		switch {
		case r < 0x80:
			units++
		case isCJK(r):
			units += 4
		default:
			units += 2
		}
	}
	return (units + 3) / 4
}

// isCJK 覆盖 CJK 部首与标点、假名、统一表意文字、韩文和全角字符。
func isCJK(r rune) bool {
	return r >= 0x2E80 && r <= 0x9FFF ||
		r >= 0xAC00 && r <= 0xD7AF ||
		r >= 0xF900 && r <= 0xFAFF ||
		r >= 0xFF00 && r <= 0xFFEF
}

// MessageTokens 估算一条消息的 token；图片不在文本里，按固定值补上。
func MessageTokens(message model.Message) int {
	tokens := EstimateTokens(message.Content)
	if message.ImageID != "" {
		tokens += imageTokenEstimate
	}
	return tokens
}

func TotalTokens(rows []model.PromptHistory) int {
	total := 0
	for i := range rows {
		total += MessageTokens(rows[i].Message)
	}
	return total
}
