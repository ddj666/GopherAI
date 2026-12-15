package code

//code响应状态码

type Code int64

const (
	CodeSuccess Code = 1000

	CodeInvalidParams    Code = 2001
	CodeUserNotExist     Code = 2003
	CodeInvalidPassword  Code = 2004
	CodeInvalidToken     Code = 2006
	CodeRecordNotFound   Code = 2009
	CodeInvalidChatImage Code = 2011

	CodeServerBusy Code = 4001
)

var msg = map[Code]string{
	CodeSuccess: "success",

	CodeInvalidParams:    "请求参数错误",
	CodeUserNotExist:     "用户不存在",
	CodeInvalidPassword:  "用户名或密码错误",
	CodeInvalidToken:     "无效的Token",
	CodeRecordNotFound:   "记录不存在",
	CodeInvalidChatImage: "请选择不超过 5 MB 的 JPEG、PNG 或 WebP 图片",

	CodeServerBusy: "服务繁忙",
}

// Msg 获取响应消息
func (code Code) Msg() string {
	if m, ok := msg[code]; ok {
		return m
	}
	return msg[CodeServerBusy]
}
