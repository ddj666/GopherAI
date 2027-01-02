package mysql

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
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

const sessionSearchTime = "CAST(COALESCE(s.created_at, '1970-01-01 00:00:00') AS DATETIME(6))"
const messageSearchTime = "CAST(COALESCE(m.created_at, '1970-01-01 00:00:00') AS DATETIME(6))"
const sessionSearchFields = `s.id AS session_id, COALESCE(s.title,'') AS session_title,
 ` + sessionSearchTime + ` AS session_created_at,
 CAST(COALESCE(s.updated_at,s.created_at,'1970-01-01 00:00:00') AS DATETIME(6)) AS session_updated_at`

// Titles sort before all messages. Only read the second partition if the
// page (including its lookahead row) isn't full. Use the same read view.
func searchPage(tx *gorm.DB, user, query string, cursor *searchCursor, want int, page *HistorySearchPage) error {
	pattern := HistoryContains(query)
	if cursor == nil || cursor.Kind == 0 {
		q := `SELECT ` + sessionSearchFields + `, s.title AS snippet, ` + sessionSearchTime + ` AS created_at
   FROM sessions AS s WHERE s.user_name=? AND s.deleted_at IS NULL AND s.title LIKE ? ESCAPE '!'`
		args := []any{user, pattern}
		if cursor != nil {
			q += " AND (" + sessionSearchTime + ",s.id)<(?,?)"
			args = append(args, cursor.At, cursor.SessionID)
		}
		q += " ORDER BY created_at DESC,s.id DESC LIMIT ?"
		if err := tx.Raw(q, append(args, want)...).Scan(&page.Items).Error; err != nil {
			return err
		}
		want -= len(page.Items)
		if want == 0 {
			return nil
		}
	}

	// Keep only the keys while sorting. Compute excerpts and resolve late
	// replies through HistoryTurnOrder for at most one page.
	q := `SELECT 1 AS kind,` + sessionSearchFields + `,m.id AS message_id,` + HistoryTurnOrder + ` AS turn_id,
 IF(m.is_user,'user','assistant') AS role,
 SUBSTRING(m.content,GREATEST(1,LOCATE(?,m.content)-35),155) AS snippet,h.created_at
 FROM (SELECT m.id,s.id AS session_id,` + messageSearchTime + ` AS created_at FROM messages AS m
 JOIN sessions AS s ON s.id=m.session_id AND s.user_name=m.user_name AND s.deleted_at IS NULL
 WHERE m.user_name=? AND m.content LIKE ? ESCAPE '!'`
	args := []any{query, user, pattern}
	if cursor != nil && cursor.Kind == 1 {
		q += " AND (" + messageSearchTime + ",s.id,m.id)<(?,?,?)"
		args = append(args, cursor.At, cursor.SessionID, cursor.MessageID)
	}
	q += ` ORDER BY created_at DESC,s.id DESC,m.id DESC LIMIT ?) h
 JOIN messages m ON m.id=h.id
 JOIN sessions s ON s.id=h.session_id
 LEFT JOIN chat_turns r ON r.reply_id=m.id AND r.session_id=m.session_id AND r.user_name=m.user_name
 ORDER BY h.created_at DESC,h.session_id DESC,h.id DESC`
	var messages []HistorySearchItem
	if err := tx.Raw(q, append(args, want)...).Scan(&messages).Error; err != nil {
		return err
	}
	page.Items = append(page.Items, messages...)
	return nil
}

func (s *ChatStore) SearchHistory(ctx context.Context, userName, keywords, before string, limit int) (HistorySearchPage, error) {
	page := HistorySearchPage{Items: []HistorySearchItem{}}
	keywords = strings.TrimSpace(keywords)
	if keywords == "" || utf8.RuneCountInString(keywords) > 100 || limit < 1 || limit > 50 {
		return page, ErrInvalidHistorySearch
	}
	var next *searchCursor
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
		next = &cursor
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return searchPage(tx, userName, keywords, next, limit+1, &page)
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return HistorySearchPage{}, err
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
