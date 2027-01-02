package chatimage

import (
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/model"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/gorm"
)

const (
	pending  = mysqlstore.ImagePending
	deleting = "deleting"
)

func ReapExpired(ctx context.Context, db *gorm.DB) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		batch, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := purgeExpired(db.WithContext(batch), time.Now().UTC())
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("purge expired chat images: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func purgeExpired(db *gorm.DB, now time.Time) error {
	var images []model.ChatImage
	// Pending entries and failed deletions are each bounded per run.
	for _, status := range []string{pending, deleting} {
		var batch []model.ChatImage
		query := db.Where("status = ? AND expires_at <= ?", status, now)
		if status == deleting {
			query = query.Where("next_retry_at IS NULL OR next_retry_at <= ?", now).Order("next_retry_at")
		}
		if err := query.Order("expires_at, id").Limit(100).Find(&batch).Error; err != nil {
			return err
		}
		images = append(images, batch...)
	}

	var failures []error
	for _, record := range images {
		if err := purgeImage(db, record, now); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func purgeImage(db *gorm.DB, record model.ChatImage, now time.Time) error {
	// Reserve a short lease before disk I/O, so a crashed worker can be retried.
	claim := db.Model(&model.ChatImage{}).Where("id = ? AND status = ? AND expires_at <= ?", record.ID, record.Status, now).
		Where("next_retry_at IS NULL OR next_retry_at <= ?", now).
		Updates(map[string]any{"status": deleting, "next_retry_at": now.Add(time.Minute)})
	if claim.Error != nil || claim.RowsAffected == 0 {
		return claim.Error
	}

	path, err := imagePath(record.UserName, record.ID)
	if err != nil {
		return recordDeleteFailure(db, record, now, "invalid_path", err)
	}
	for _, file := range []struct{ path, kind string }{{path, "original"}, {path + ".model.jpg", "model_copy"}} {
		if err := os.Remove(file.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return recordDeleteFailure(db, record, now, file.kind, err)
		}
	}
	return db.Where("id = ? AND status = ?", record.ID, deleting).Delete(&model.ChatImage{}).Error
}

func recordDeleteFailure(db *gorm.DB, record model.ChatImage, now time.Time, kind string, cause error) error {
	delay := time.Hour
	switch record.DeleteAttempts {
	case 0:
		delay = time.Minute
	case 1:
		delay = 5 * time.Minute
	case 2:
		delay = 30 * time.Minute
	}
	err := db.Model(&model.ChatImage{}).Where("id = ? AND status = ?", record.ID, deleting).Updates(map[string]any{
		"delete_attempts": gorm.Expr("delete_attempts + 1"), "next_retry_at": now.Add(delay), "last_delete_error": kind,
	}).Error
	return errors.Join(fmt.Errorf("remove chat image %s (%s): %w", record.ID, kind, cause), err)
}
