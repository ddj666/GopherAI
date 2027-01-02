package session

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/domain/identity"
	"GopherAI/model"

	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxSessionTitleRunes = 20

var (
	ErrInvalidSessionTitle = errors.New("会话标题需要在 1 到 40 个字之间。")
	ErrSessionNotFound     = errors.New("找不到这个会话。")
)

var titleWordCount = regexp.MustCompile(`约?\s*\d+\s*字(左右|以内)?`)
var titlePartCount = regexp.MustCompile(`分\s*[一二三四五六七八九十两\d]+\s*部分`)

var titleLeadWords = []string{"请帮我", "请", "帮我", "麻烦", "请你"}
var titleTopicMarkers = []string{"主题是", "主题为", "关于"}
var titleRequestWords = []string{
	"写一篇", "生成一篇", "写一段", "生成", "用一句话", "一句话",
	"总结一下", "总结", "解释一下", "解释", "介绍一下", "介绍",
	"说明一下", "说明", "查询", "查一下", "现在", "这篇的", "这篇文章的", "文章的",
}
var titleTailWords = []string{"语言平实", "语言简洁", "语言通俗", "展开"}

// DeriveTitle 从会话的第一条消息本地派生一个短标题；不调用模型。
// 标题迁移命令也复用这段逻辑，保持新旧标题规则一致。
func DeriveTitle(question string) string {
	text := strings.TrimSpace(question)
	if text == "" {
		return "新会话"
	}
	for _, word := range titleLeadWords {
		text = strings.TrimSpace(strings.TrimPrefix(text, word))
	}
	for _, marker := range titleTopicMarkers {
		if index := strings.Index(text, marker); index >= 0 {
			if candidate := trimSessionTitle(text[index+len(marker):]); candidate != "" {
				return candidate
			}
		}
	}
	text = titleWordCount.ReplaceAllString(text, "")
	text = titlePartCount.ReplaceAllString(text, "")
	for _, word := range titleRequestWords {
		text = strings.ReplaceAll(text, word, "")
	}
	for _, word := range titleTailWords {
		text = strings.ReplaceAll(text, word, "")
	}
	return trimSessionTitle(text)
}

func trimSessionTitle(text string) string {
	text = strings.TrimSpace(text)
	text = strings.Trim(text, "\"'“”‘’《》〈〉「」『』（）()")
	if index := strings.IndexAny(text, "，,。；;！？!?：:"); index >= 0 {
		text = text[:index]
	}
	text = strings.TrimSpace(text)
	text = strings.Trim(text, "\"'“”‘’《》〈〉「」『』（）()")
	if text == "" {
		return "新会话"
	}
	if utf8.RuneCountInString(text) > maxSessionTitleRunes {
		text = string([]rune(text)[:maxSessionTitleRunes])
	}
	return strings.TrimSpace(text)
}

// RenameSession 只改标题，不动 updated_at，避免会话在列表里跳位。
func (s *Service) RenameSession(ctx context.Context, userName, sessionID, title string) (model.SessionInfo, error) {
	info := model.SessionInfo{}
	if !identity.IsUUID(sessionID) {
		return info, ErrSessionNotFound
	}
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 40 {
		return info, ErrInvalidSessionTitle
	}
	for _, r := range title {
		if unicode.IsControl(r) {
			return info, ErrInvalidSessionTitle
		}
	}
	conversation, err := s.store.RenameSession(ctx, userName, sessionID, title)
	if errors.Is(err, mysqlstore.ErrNotFound) {
		return info, ErrSessionNotFound
	}
	if err != nil {
		return info, err
	}
	info.SessionID = conversation.ID
	info.Title = title
	info.CreatedAt = conversation.CreatedAt
	info.UpdatedAt = conversation.UpdatedAt
	return info, nil
}
