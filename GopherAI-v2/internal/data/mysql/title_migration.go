package mysql

import (
	"GopherAI/internal/textutil"
	"context"
	"database/sql"
	"fmt"

	"GopherAI/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	derivedTitlesMigration = "session-derived-titles-v1"
	titleMigrationBatch    = 200
)

type sessionDataMigration struct {
	Name   string `gorm:"primaryKey;size:64"`
	LastID string `gorm:"size:36;not null"`
	Done   bool   `gorm:"not null"`
}

// MigrateDerivedTitles 按新的标题规则修正旧会话标题。derive 由调用方传入，
// 保持迁移命令和新建会话使用同一套派生规则。
func MigrateDerivedTitles(ctx context.Context, database *gorm.DB, derive func(string) string) error {
	db := database.WithContext(ctx)
	if err := db.AutoMigrate(&sessionDataMigration{}); err != nil {
		return err
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&sessionDataMigration{Name: derivedTitlesMigration}).Error; err != nil {
		return err
	}
	// This also makes the command usable before the updated application starts.
	if !db.Migrator().HasColumn(&model.Session{}, "TitleManuallySet") {
		if err := db.Migrator().AddColumn(&model.Session{}, "TitleManuallySet"); err != nil &&
			!db.Migrator().HasColumn(&model.Session{}, "TitleManuallySet") {
			return err
		}
	}

	for {
		done := false
		err := db.Transaction(func(tx *gorm.DB) error {
			var migration sessionDataMigration
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&migration, "name = ?", derivedTitlesMigration).Error; err != nil {
				return err
			}
			if migration.Done {
				done = true
				return nil
			}
			var batch []struct {
				ID           string
				Title        string
				FirstContent *string
			}
			first := tx.Table("messages AS m").Select("m.content").
				Where("m.session_id = sessions.id AND m.user_name = sessions.user_name AND m.is_user = ?", true).
				Order("m.id ASC").Limit(1)
			err := tx.Model(&model.Session{}).Select("id, title, (?) AS first_content", first).
				Where("id > ? AND title_manually_set = ?", migration.LastID, false).Order("id ASC").Limit(titleMigrationBatch).Scan(&batch).Error
			if err != nil {
				return err
			}
			for _, row := range batch {
				if row.FirstContent == nil {
					continue
				}
				old, _ := textutil.TruncateRunes(*row.FirstContent, 100, false)
				title := derive(*row.FirstContent)
				if row.Title != old || row.Title == title {
					continue
				}
				err := tx.Model(&model.Session{}).Where("id = ? AND title_manually_set = ? AND BINARY title = ?", row.ID, false, row.Title).
					UpdateColumn("title", title).Error
				if err != nil {
					return fmt.Errorf("update legacy session title: %w", err)
				}
			}
			if len(batch) > 0 {
				migration.LastID = batch[len(batch)-1].ID
			}
			done = len(batch) < titleMigrationBatch
			return tx.Model(&migration).Updates(map[string]any{"last_id": migration.LastID, "done": done}).Error
		}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil || done {
			return err
		}
	}
}
