package mysql

import (
	"GopherAI/internal/domain/external"
	"GopherAI/model"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	driver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"os"
	"time"
)

// Receipt, history version, image binding and message are a single commit.
// A stable ID is supplied by the producer, never derived from the text.
func (s *ChatStore) SaveExternal(ctx context.Context, m external.Message, check func(string, string) error) (bool, error) {
	var dup bool
	// Avoid logging the raw delivery or the producer ID on duplicate key errors.
	err := s.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sess model.Session
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,user_name").Where("id=? AND user_name=?", m.SessionID, m.UserName).Take(&sess).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return external.ErrInvalid
		}
		if err != nil {
			return err
		}
		if sess.UserName != m.UserName || sess.ID != m.SessionID {
			return external.ErrInvalid
		}
		var receipt model.ExternalMessageReceipt
		if m.EventID != "" {
			payload, err := json.Marshal(m)
			if err != nil {
				return external.ErrInvalid
			}
			receipt = model.ExternalMessageReceipt{Source: "Message", UserName: m.UserName, SessionID: m.SessionID, EventID: m.EventID, PayloadDigest: fmt.Sprintf("%x", sha256.Sum256(payload))}
			if err := tx.Create(&receipt).Error; err != nil {
				var de *driver.MySQLError
				if !errors.As(err, &de) || de.Number != 1062 {
					return err
				}
				var prior model.ExternalMessageReceipt
				if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("source=? AND user_name=? AND event_id=?", receipt.Source, m.UserName, m.EventID).Take(&prior).Error; e != nil {
					return e
				}
				if prior.PayloadDigest != receipt.PayloadDigest || prior.MessageID == 0 {
					return external.ErrConflict
				}
				dup = true
				return nil
			}
		}
		row := model.Message{UserName: m.UserName, SessionID: m.SessionID, IsUser: m.IsUser, Content: m.Content, ImageID: m.ImageID}
		if m.ImageID != "" {
			var image model.ChatImage
			e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND user_name=?", m.ImageID, m.UserName).Take(&image).Error
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return external.ErrInvalid
			}
			if e != nil {
				return e
			}
			if check == nil || image.UserName != m.UserName || image.ID != m.ImageID {
				return external.ErrInvalid
			}
			row.ImageDimensions, e = attachChatImage(tx, m.UserName, m.ImageID, check)
			if errors.Is(e, os.ErrNotExist) {
				return external.ErrInvalid
			}
			if e != nil {
				return e
			}
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if receipt.ID != 0 {
			if err := tx.Model(&receipt).UpdateColumn("message_id", row.ID).Error; err != nil {
				return err
			}
		}
		if _, e := AdvanceHistoryVersion(tx, m.SessionID); e != nil {
			return e
		}
		return tx.Model(&sess).UpdateColumn("updated_at", time.Now()).Error
	})
	return dup, classifyStorageError(err)
}
