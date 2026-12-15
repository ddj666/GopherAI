package mysql

import (
	"context"
	"errors"
	"testing"

	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/storage"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

// D12：数据库临时错误统一转换成公共临时存储错误，原始错误仍然可以定位。
func TestClassifyStorageErrorMarksTemporary(t *testing.T) {
	for _, number := range []uint16{1040, 1205, 1213, 2002, 2003, 2006, 2013} {
		err := classifyStorageError(&mysqlDriver.MySQLError{Number: number})
		if !errors.Is(err, storage.ErrTemporary) {
			t.Fatalf("错误 %d 没有标记为临时存储错误：%v", number, err)
		}
		var driverErr *mysqlDriver.MySQLError
		if !errors.As(err, &driverErr) || driverErr.Number != number {
			t.Fatalf("错误 %d 的原始信息丢失：%v", number, err)
		}
	}
}

// D13：取消和超时保持原样，不会被当成可以补试的临时错误。
func TestClassifyStorageErrorKeepsCancelAndTimeout(t *testing.T) {
	if err := classifyStorageError(context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误被改写：%v", err)
	}
	if err := classifyStorageError(context.DeadlineExceeded); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("超时错误被改写：%v", err)
	}
}

// D15：不可恢复的数据库错误保持原样，由业务按失败流程处理。
func TestClassifyStorageErrorKeepsPermanentError(t *testing.T) {
	err := classifyStorageError(&mysqlDriver.MySQLError{Number: 1064})
	if errors.Is(err, storage.ErrTemporary) {
		t.Fatal("字段错误不应被标记为临时错误")
	}
	var driverErr *mysqlDriver.MySQLError
	if !errors.As(err, &driverErr) || driverErr.Number != 1064 {
		t.Fatalf("原始错误丢失：%v", err)
	}
}

// 重复的问答请求转换成业务错误，调用方据此返回已有结果。
func TestClassifyTurnWriteErrorMarksDuplicate(t *testing.T) {
	err := classifyTurnWriteError(&mysqlDriver.MySQLError{Number: 1062})
	if !errors.Is(err, chat.ErrDuplicateTurn) {
		t.Fatalf("重复请求没有转换成业务错误：%v", err)
	}
}
