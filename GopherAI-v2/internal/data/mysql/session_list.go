package mysql

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"GopherAI/internal/domain/identity"
	"GopherAI/model"

	"gorm.io/gorm"
)

const sessionPageSize = 30

var ErrInvalidSessionCursor = errors.New("会话列表游标无效。")

type SessionPage struct {
	Sessions   []model.SessionInfo
	NextBefore *string
}

func encodeSessionCursor(updatedAt time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(updatedAt.Format(time.RFC3339Nano) + "|" + id))
}

func decodeSessionCursor(cursor string) (time.Time, string, error) {
	if cursor == "" || len(cursor) > 100 {
		return time.Time{}, "", ErrInvalidSessionCursor
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	stamp, id, found := strings.Cut(string(data), "|")
	updatedAt, timeErr := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || !found || timeErr != nil || !identity.IsUUID(id) {
		return time.Time{}, "", ErrInvalidSessionCursor
	}
	return updatedAt, id, nil
}

func (s *ChatStore) ListSavedSessions(ctx context.Context, userName string, before *string) (SessionPage, error) {
	db := s.db.WithContext(ctx)
	pageQuery := db.Model(&model.Session{}).Select("id AS session_id, title, created_at, updated_at").
		Where("user_name = ?", userName).Order("updated_at DESC, id DESC").Limit(sessionPageSize + 1)
	if before != nil {
		stamp, id, err := decodeSessionCursor(*before)
		if err != nil {
			return SessionPage{}, err
		}
		pageQuery = beforeSession(pageQuery, stamp, id)
	}
	// Number all active sessions for this account once, then look up the page by ID.
	// Legacy sessions without a creation time keep number 1 and don't count toward other ranks.
	numbers := db.Model(&model.Session{}).
		Select("id, ROW_NUMBER() OVER (ORDER BY created_at ASC, id ASC) AS number").
		Where("user_name = ? AND created_at IS NOT NULL", userName)
	page := SessionPage{Sessions: []model.SessionInfo{}}
	err := db.Table("(?) AS p", pageQuery).Select("p.*, COALESCE(n.number, 1) AS number").
		Joins("LEFT JOIN (?) AS n ON n.id = p.session_id", numbers).
		Order("p.updated_at DESC, p.session_id DESC").Scan(&page.Sessions).Error
	if err != nil {
		return SessionPage{}, err
	}
	if len(page.Sessions) > sessionPageSize {
		page.Sessions = page.Sessions[:sessionPageSize]
		last := page.Sessions[sessionPageSize-1]
		cursor := encodeSessionCursor(last.UpdatedAt, last.SessionID)
		page.NextBefore = &cursor
	}
	return page, nil
}

func beforeSession(query *gorm.DB, updatedAt time.Time, id string) *gorm.DB {
	if updatedAt.IsZero() {
		return query.Where("updated_at IS NULL AND id < ?", id)
	}
	// Pass the original wall-clock value back to MySQL without a driver timezone conversion.
	stamp := updatedAt.Format("2006-01-02 15:04:05.999999")
	return query.Where("(updated_at < ? OR (updated_at = ? AND id < ?) OR updated_at IS NULL)", stamp, stamp, id)
}
