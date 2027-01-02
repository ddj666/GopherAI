package chat

import "errors"

var (
	ErrResultInconsistent = errors.New("问答结果暂时无法读取，请稍后核对。")
	ErrExecutionConflict  = errors.New("该次生成已结束，请检查当前结果。")
	ErrTurnConflict       = errors.New("发送编号与原消息不匹配。")
	// ErrDuplicateTurn 表示同一个请求编号已经存在，调用方应返回已有结果而不是重新生成。
	ErrDuplicateTurn = errors.New("duplicate turn request")
	ErrAccountBusy   = errors.New("同时生成的会话已达上限，请稍后再试。")
	ErrSessionBusy   = errors.New("本会话还有一条回复正在生成。")
	ErrRetryNotFound = errors.New("没有找到要重试的消息。")
	ErrImageNotFound = errors.New("找不到这张图片，请重新上传后发送。")
)

const ImageMissing = "image_missing"

// Older rows have no code. Only those rows use the known legacy text.
func StoredFailureCode(message string) string {
	if message == "找不到这张图片，请重新上传后发送。" {
		return ImageMissing
	}
	return ""
}

func FailureCode(code, message string) string {
	if code != "" {
		return code
	}
	return StoredFailureCode(message)
}
