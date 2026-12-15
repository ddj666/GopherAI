package mysql

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalidHistorySearch = errors.New("请输入有效的搜索关键词或游标。")

type HistorySearchItem struct {
	SessionID        string    `json:"sessionId"`
	SessionTitle     string    `json:"sessionTitle"`
	SessionCreatedAt time.Time `json:"sessionCreatedAt"`
	SessionUpdatedAt time.Time `json:"sessionUpdatedAt"`
	MessageID        uint      `json:"messageId,omitempty"`
	TurnID           uint      `json:"turnId,omitempty"`
	Role             string    `json:"role,omitempty"`
	Snippet          string    `json:"snippet"`
	CreatedAt        time.Time `json:"createdAt"`
	Kind             uint      `json:"-"`
}

type HistorySearchPage struct {
	Items      []HistorySearchItem `json:"items"`
	NextBefore *string             `json:"nextBefore"`
}

type searchCursor struct {
	Query     string
	Kind      uint
	At        string
	SessionID string
	MessageID uint
}

const searchTimeLayout = "2006-01-02 15:04:05.000000"

const searchSQL = `
SELECT * FROM (
	SELECT 0 AS kind, s.id AS session_id, COALESCE(s.title, '') AS session_title,
		CAST(COALESCE(s.created_at, '1970-01-01 00:00:00') AS DATETIME(6)) AS session_created_at,
		CAST(COALESCE(s.updated_at, s.created_at, '1970-01-01 00:00:00') AS DATETIME(6)) AS session_updated_at,
		0 AS message_id, 0 AS turn_id, '' AS role, s.title AS snippet,
		CAST(COALESCE(s.created_at, '1970-01-01 00:00:00') AS DATETIME(6)) AS created_at
	FROM sessions AS s
	WHERE s.user_name = ? AND s.deleted_at IS NULL AND s.title LIKE ? ESCAPE '!'
	UNION ALL
	SELECT 1, s.id, COALESCE(s.title, ''),
		CAST(COALESCE(s.created_at, '1970-01-01 00:00:00') AS DATETIME(6)),
		CAST(COALESCE(s.updated_at, s.created_at, '1970-01-01 00:00:00') AS DATETIME(6)),
		m.id, ` + HistoryTurnOrder + `, IF(m.is_user, 'user', 'assistant'),
		SUBSTRING(m.content, GREATEST(1, LOCATE(?, m.content) - 35), 155),
		CAST(COALESCE(m.created_at, '1970-01-01 00:00:00') AS DATETIME(6))
	FROM messages AS m
	JOIN sessions AS s ON s.id = m.session_id AND s.user_name = m.user_name AND s.deleted_at IS NULL
	LEFT JOIN chat_turns AS r ON r.reply_id = m.id AND r.session_id = m.session_id AND r.user_name = m.user_name
	WHERE m.user_name = ? AND m.content LIKE ? ESCAPE '!'
) AS hits`

func (s *ChatStore) SearchHistory(ctx context.Context, userName, keywords, before string, limit int) (HistorySearchPage, error) {
	page := HistorySearchPage{Items: []HistorySearchItem{}}
	keywords = strings.TrimSpace(keywords)
	if keywords == "" || utf8.RuneCountInString(keywords) > 100 || limit < 1 || limit > 50 {
		return page, ErrInvalidHistorySearch
	}
	escaped := HistoryContains(keywords)
	sql := searchSQL
	args := []any{userName, escaped, keywords, userName, escaped}
	if len(before) > 1200 {
		return page, ErrInvalidHistorySearch
	}
	if before != "" {
		data, err := base64.RawURLEncoding.DecodeString(before)
		var cursor searchCursor
		if err != nil || json.Unmarshal(data, &cursor) != nil ||
			cursor.Query != keywords || cursor.Kind > 1 || (cursor.Kind == 0) != (cursor.MessageID == 0) ||
			cursor.SessionID == "" || utf8.RuneCountInString(cursor.SessionID) > 36 {
			return page, ErrInvalidHistorySearch
		}
		if _, err := time.Parse(searchTimeLayout, cursor.At); err != nil {
			return page, ErrInvalidHistorySearch
		}
		sql += " WHERE kind > ? OR (kind = ? AND (created_at, session_id, message_id) < (?, ?, ?))"
		args = append(args, cursor.Kind, cursor.Kind, cursor.At, cursor.SessionID, cursor.MessageID)
	}
	sql += " ORDER BY kind ASC, created_at DESC, session_id DESC, message_id DESC LIMIT ?"
	args = append(args, limit+1)
	if err := s.db.WithContext(ctx).Raw(sql, args...).Scan(&page.Items).Error; err != nil {
		return page, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[limit-1]
		data, err := json.Marshal(searchCursor{
			Query: keywords, Kind: last.Kind, At: last.CreatedAt.Format(searchTimeLayout),
			SessionID: last.SessionID, MessageID: last.MessageID,
		})
		if err != nil {
			return page, err
		}
		next := base64.RawURLEncoding.EncodeToString(data)
		page.NextBefore = &next
	}
	return page, nil
}

func HistoryContains(text string) string {
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(text) + "%"
}
