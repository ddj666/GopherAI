package chat

import "errors"

var (
	ErrTurnConflict = errors.New("发送编号与原消息不匹配。")
	// ErrDuplicateTurn 表示同一个请求编号已经存在，调用方应返回已有结果而不是重新生成。
	ErrDuplicateTurn = errors.New("duplicate turn request")
	ErrSessionBusy   = errors.New("本会话还有一条回复正在生成。")
	ErrRetryNotFound = errors.New("没有找到要重试的消息。")
	ErrImageNotFound = errors.New("找不到这张图片，请重新上传后发送。")
)

const ImageMissing = "image_missing"

// Existing turns store a failure message, not a separate error-code column.
func StoredFailureCode(message string) string {
	if message == ErrImageNotFound.Error() || message == "找不到这张图片，请重新上传后发送。" {
		return ImageMissing
	}
	return ""
}
