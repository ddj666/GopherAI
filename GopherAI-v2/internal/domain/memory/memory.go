package memory

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// 记忆状态：active 为当前有效，superseded 已被新记录替代，deleted 为用户主动删除。
const (
	StatusActive     = "active"
	StatusSuperseded = "superseded"
	StatusDeleted    = "deleted"
)

// NewGroupID 为一次新增事项建立逻辑编号；同名事项可以有各自独立的生命周期。
func NewGroupID() string { return uuid.NewString() }

var (
	ErrInvalidMemory = errors.New("请填写有效的事项名称、类别和内容。")
	ErrSummaryStale  = errors.New("memory summary input changed")
	ErrMemoryLimit   = errors.New("此会话已保存 20 条事项，请先删除一条。")
)

// SummaryMode 区分摘要的增量更新和资料范围变化后的完整重建。
type SummaryMode uint8

const (
	// SummaryIncremental 只允许摘要覆盖位置向前推进。
	SummaryIncremental SummaryMode = iota
	// SummaryRebuild 允许按当前资料范围重新建立摘要，覆盖位置可以后退。
	SummaryRebuild
)

// Version 是一次后台摘要任务开始时的记忆版本和摘要版本，提交结果时用于放弃过期结果。
type Version struct {
	MemoryRevision  uint64
	SummaryRevision uint64
}

type Input struct {
	Key             string `json:"key"`
	Kind            string `json:"kind"`
	Content         string `json:"content"`
	SourceMessageID uint   `json:"sourceMessageId"`
}

func Key(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), "_")
}

func Normalize(input Input) (Input, error) {
	input.Key = Key(input.Key)
	input.Content = strings.TrimSpace(input.Content)
	if input.Key == "" || utf8.RuneCountInString(input.Key) > 64 ||
		strings.ContainsFunc(input.Key, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-'
		}) || (input.Kind != "decision" && input.Kind != "preference" && input.Kind != "constraint") ||
		input.Content == "" || utf8.RuneCountInString(input.Content) > 320 || Sensitive(input.Content) {
		return Input{}, ErrInvalidMemory
	}
	return input, nil
}

var memorySecret = regexp.MustCompile(`(?i)密码|口令|密钥|验证码|私钥|访问令牌|api[ _-]?key|secret|password|bearer\s|token\s*[:=]|sk-[a-z0-9]{8,}`)
var memoryUncertain = regexp.MustCompile(`(?i)[?？]|建议|考虑|假设|要不要|是否|也许|可能|例如|暂定|曾经|以前|如果|举例|根据.{0,6}(资料|文档)|资料.{0,4}(显示|写着)|\b(maybe|could|suggest)\b`)
var memoryConfirmed = regexp.MustCompile(`(?i)决定|确定|确认|定为|改为|改成|改用|调整为|调整到|调到|以后|后续|偏好|喜欢|必须|禁止|不使用|不要|采用|使用|\b(decided|prefer|must|will use)\b`)

func Sensitive(text string) bool {
	return memorySecret.MatchString(text)
}

func Confirms(source, excerpt string) bool {
	return !Sensitive(source) && !memoryUncertain.MatchString(source) &&
		strings.Contains(source, excerpt) && memoryConfirmed.MatchString(excerpt)
}
