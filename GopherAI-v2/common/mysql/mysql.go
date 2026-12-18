package mysql

import (
	"context"
	"fmt"
	"time"

	"GopherAI/common/metrics"
	"GopherAI/config"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/model"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open() (*gorm.DB, error) {
	host := config.GetConfig().MysqlHost
	port := config.GetConfig().MysqlPort
	dbname := config.GetConfig().MysqlDatabaseName
	username := config.GetConfig().MysqlUser
	password := config.GetConfig().MysqlPassword
	charset := config.GetConfig().MysqlCharset

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=%s&parseTime=true&loc=Local", username, password, host, port, dbname, charset)

	var log logger.Interface
	if gin.Mode() == "debug" {
		log = logger.Default.LogMode(logger.Info)
	} else {
		log = logger.Default
	}

	db, err := gorm.Open(mysql.New(mysql.Config{
		DSN:                       dsn,
		DefaultStringSize:         256,
		DisableDatetimePrecision:  true,
		DontSupportRenameIndex:    true,
		DontSupportRenameColumn:   true,
		SkipInitializeWithVersion: false,
	}), &gorm.Config{
		Logger: metrics.DatabaseLogger(log),
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	return db, nil
}

// OpenMigrated prepares the schema without marking other processes' turns as interrupted.
func OpenMigrated() (*gorm.DB, error) {
	db, err := Open()
	if err != nil {
		return nil, err
	}
	return db, migration(db)
}

func InitMysql() (*gorm.DB, error) {
	db, err := OpenMigrated()
	if err != nil {
		return db, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var sessions []string
		if err := tx.Model(&model.ChatTurn{}).Where("status = ?", model.ChatProcessing).Distinct("session_id").Order("session_id").Pluck("session_id", &sessions).Error; err != nil {
			return err
		}
		for _, id := range sessions {
			version, err := mysqlstore.AdvanceHistoryVersion(tx, id)
			if err != nil {
				return err
			}
			if err := tx.Model(&model.ChatTurn{}).Where("session_id = ? AND status = ?", id, model.ChatProcessing).
				Updates(map[string]any{"status": model.ChatFailed, "error_message": "服务已重启，请重试此条消息。", "history_version": version}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return db, err
}

func migration(db *gorm.DB) error {
	// attempt_revision 为本轮新增字段：升级前的失败时间没有版本信息，迁移后不再作为退避依据。
	upgradingSummaryAttempt := !db.Migrator().HasColumn(&model.SessionSummary{}, "attempt_revision")
	if err := db.AutoMigrate(
		new(model.User),
		new(model.Session),
		new(model.Message),
		new(model.ChatTurn),
		new(model.ChatImage),
		new(model.ImageAsset),
		new(model.Document),
		new(model.DocumentSection),
		new(model.DocumentVectorIndex),
		new(model.DocumentVectorJob),
		new(model.SessionDocument),
		new(model.SessionSummary),
		new(model.SessionMemory),
		new(model.MemorySnapshotCleanupJob),
	); err != nil {
		return err
	}
	if upgradingSummaryAttempt {
		if err := db.Model(&model.SessionSummary{}).Where("attempt_revision = 0").
			UpdateColumn("last_attempt_at", nil).Error; err != nil {
			return err
		}
	}
	if err := mysqlstore.BackfillMemoryGroups(context.Background(), db); err != nil {
		return err
	}
	return db.Model(&model.Document{}).Where("size_bytes = 0 OR uploaded_at IS NULL").
		UpdateColumns(map[string]any{
			"size_bytes":  gorm.Expr("OCTET_LENGTH(content)"),
			"uploaded_at": gorm.Expr("COALESCE(uploaded_at, updated_at)"),
		}).Error
}
