package mysql

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"

	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/storage"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

// classifyStorageError 把驱动错误转换成业务可以判断的公共错误。
// 取消和超时保持原样，由调用方直接结束；其余错误保留原始内容供日志和排查使用。
func classifyStorageError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var driverErr *mysqlDriver.MySQLError
	if errors.As(err, &driverErr) {
		switch driverErr.Number {
		case 1040, 1205, 1213, 2002, 2003, 2006, 2013:
			return fmt.Errorf("%w: %w", storage.ErrTemporary, err)
		}
	}
	var network *net.OpError
	if errors.As(err, &network) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, mysqlDriver.ErrInvalidConn) {
		return fmt.Errorf("%w: %w", storage.ErrTemporary, err)
	}
	return err
}

// classifyTurnWriteError 把重复的问答请求转换成业务错误，调用方据此返回已有结果。
func classifyTurnWriteError(err error) error {
	var driverErr *mysqlDriver.MySQLError
	if errors.As(err, &driverErr) && driverErr.Number == 1062 {
		return fmt.Errorf("%w: %w", chat.ErrDuplicateTurn, err)
	}
	return err
}
