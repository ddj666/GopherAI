package metrics

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type databaseKey struct{}

type DBGroup int

const (
	DBOther DBGroup = iota
	DBOwnership
	DBHistory
	DBSummary
	DBDocument
	DBTurn
	DBTitle
	DBImage
	DBMemory
	dbGroupCount
)

var dbGroupNames = [...]string{"other", "ownership", "history", "summary", "document", "turn", "title", "image", "memory"}

type databaseStats struct {
	queries int
	elapsed time.Duration
}

func GroupQueries(db *gorm.DB, group DBGroup) *gorm.DB {
	ctx := db.Statement.Context
	if ctx == nil || From(ctx) == nil {
		return db
	}
	return db.WithContext(context.WithValue(ctx, databaseKey{}, group))
}

type databaseLogger struct{ logger.Interface }

func DatabaseLogger(base logger.Interface) logger.Interface { return databaseLogger{base} }

func (l databaseLogger) LogMode(level logger.LogLevel) logger.Interface {
	return DatabaseLogger(l.Interface.LogMode(level))
}

func (l databaseLogger) ParamsFilter(ctx context.Context, sql string, params ...interface{}) (string, []interface{}) {
	if filter, ok := l.Interface.(interface {
		ParamsFilter(context.Context, string, ...interface{}) (string, []interface{})
	}); ok {
		return filter.ParamsFilter(ctx, sql, params...)
	}
	return sql, params
}

func (l databaseLogger) Trace(ctx context.Context, started time.Time, sql func() (string, int64), err error) {
	if m := From(ctx); m != nil {
		duration := time.Since(started)
		m.mu.Lock()
		m.dbQueries++
		m.dbTime += duration
		group, _ := ctx.Value(databaseKey{}).(DBGroup)
		m.dbGroups[group].queries++
		m.dbGroups[group].elapsed += duration
		if group == DBHistory {
			m.times[History] += duration
		}
		m.mu.Unlock()
	}
	l.Interface.Trace(ctx, started, sql, err)
}
