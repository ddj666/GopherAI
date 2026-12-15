package storage

import "errors"

// ErrTemporary 表示可以立即重试的临时存储故障：连接中断、锁等待超时、连接数耗尽等。
// 数据层负责把具体驱动错误转换成它，应用层只判断业务重试策略，不再识别数据库类型。
var ErrTemporary = errors.New("temporary storage failure")
