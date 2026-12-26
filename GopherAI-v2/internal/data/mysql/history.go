package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

const historyPageSize = 50

// An assistant reply belongs next to the user message that started its turn.
const HistoryTurnOrder = "COALESCE(r.user_message_id, m.id)"

type historyRow struct {
	model.Message
	TurnID uint
}

var ErrInvalidHistoryCursor = errors.New("历史消息游标无效。")

type AutoHistoryMessage struct {
	ErrorCode   string     `json:"errorCode,omitempty"`
	TaskPlan    *chat.Plan `json:"taskPlan,omitempty"`
	ExecutionID string     `json:"executionId,omitempty"`
	model.History
	ID        uint                     `json:"id"`
	TurnID    uint                     `json:"turnId"`
	RequestID string                   `json:"requestId,omitempty"`
	Status    chat.TurnStatus          `json:"status,omitempty"`
	Error     string                   `json:"message,omitempty"`
	Sources   []string                 `json:"sources,omitempty"`
	Citations []model.DocumentCitation `json:"citations,omitempty"`
	Steps     []model.ToolStep         `json:"steps,omitempty"`
}

type HistoryRefresh struct {
	Since               uint64
	FirstTurn, LastTurn uint
}

type HistoryPage struct {
	NextAfter       *string              `json:"nextAfter"`
	TargetMessageID uint                 `json:"targetMessageId,omitempty"`
	HistoryVersion  string               `json:"historyVersion"`
	Changed         []AutoHistoryMessage `json:"changed,omitempty"`
	ChangesOverflow bool                 `json:"changesOverflow,omitempty"`
	History         []AutoHistoryMessage `json:"history"`
	NextBefore      *string              `json:"nextBefore"`
	Total           int                  `json:"total"`
	TotalPages      int                  `json:"totalPages"`
}

func (s *ChatStore) SavedHistory(ctx context.Context, userName, sessionID string, before *string, refresh *HistoryRefresh) (HistoryPage, error) {
	var cursorTurn, cursorMessage uint
	if before != nil {
		var err error
		cursorTurn, cursorMessage, err = parseHistoryCursor(*before)
		if err != nil {
			return HistoryPage{}, err
		}
	}

	page := HistoryPage{History: []AutoHistoryMessage{}}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conversation model.Session
		if err := tx.Select("id", "history_version").Where("id = ? AND user_name = ?", sessionID, userName).Take(&conversation).Error; err != nil {
			return err
		}
		page.HistoryVersion = strconv.FormatUint(conversation.HistoryVersion, 10)
		// 总条数只在第一页（before 为空）算一次；翻页响应里 total/totalPages 为 0，
		// 前端沿用第一页的页码，避免每次翻页都对同一会话做一遍 COUNT(*)。
		if before == nil {
			var total int64
			if err := tx.Model(&model.Message{}).Where("session_id = ? AND user_name = ?", sessionID, userName).
				Count(&total).Error; err != nil {
				return err
			}
			page.Total = int(total)
			page.TotalPages = (int(total) + historyPageSize - 1) / historyPageSize
		}
		query := historyRows(tx, userName, sessionID)
		if before != nil {
			query = query.Where("("+HistoryTurnOrder+", m.id) < (?, ?)", cursorTurn, cursorMessage)
		}
		var messages []historyRow
		if err := query.Order(HistoryTurnOrder + " DESC, m.id DESC").Limit(historyPageSize + 1).Find(&messages).Error; err != nil {
			return err
		}
		if len(messages) > historyPageSize {
			messages = messages[:historyPageSize]
			last := messages[len(messages)-1]
			next := strconv.FormatUint(uint64(last.TurnID), 10) + ":" + strconv.FormatUint(uint64(last.ID), 10)
			page.NextBefore = &next
		}
		slices.Reverse(messages)

		entries, err := makeHistoryEntries(tx, userName, sessionID, messages)
		if err != nil {
			return err
		}
		page.History = entries
		if refresh != nil && refresh.Since != conversation.HistoryVersion {
			if refresh.Since > conversation.HistoryVersion {
				page.ChangesOverflow = true
				return nil
			}
			var changes []model.ChatTurn
			if err := tx.Select("user_message_id", "reply_id").Where(
				"session_id = ? AND user_name = ? AND history_version > ? AND user_message_id BETWEEN ? AND ?",
				sessionID, userName, refresh.Since, refresh.FirstTurn, refresh.LastTurn).Limit(76).Find(&changes).Error; err != nil {
				return err
			}
			if len(changes) > 75 {
				page.ChangesOverflow = true
				return nil
			}
			var ids []uint
			for _, turn := range changes {
				ids = append(ids, turn.UserMessageID)
				if turn.ReplyID != nil {
					ids = append(ids, *turn.ReplyID)
				}
			}
			if len(ids) > 0 {
				var rows []historyRow
				if err := tx.Table("messages AS m").Select("m.*, "+HistoryTurnOrder+" AS turn_id").
					Joins("LEFT JOIN chat_turns AS r ON r.reply_id = m.id AND r.session_id = m.session_id AND r.user_name = m.user_name").
					Where("m.session_id = ? AND m.user_name = ? AND m.id IN ?", sessionID, userName, ids).
					Find(&rows).Error; err != nil {
					return err
				}
				page.Changed, err = makeHistoryEntries(tx, userName, sessionID, rows)
				if err != nil {
					return err
				}
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}

func makeHistoryEntries(tx *gorm.DB, userName, sessionID string, messages []historyRow) ([]AutoHistoryMessage, error) {
	entries := make([]AutoHistoryMessage, 0, len(messages))
	byMessage, err := historyTurns(tx, userName, sessionID, messages)
	if err != nil {
		return nil, err
	}
	for _, message := range messages {
		turn := byMessage[message.ID]
		entry := AutoHistoryMessage{
			History: model.History{
				IsUser: message.IsUser, Content: message.Content,
				ImageID: message.ImageID, ImageDimensions: message.ImageDimensions,
			},
			ID: message.ID, TurnID: message.TurnID, RequestID: turn.RequestID, Status: turn.Status,
		}
		if message.IsUser {
			entry.Error = turn.ErrorMessage
			entry.ErrorCode = chat.FailureCode(turn.ErrorCode, turn.ErrorMessage)
			if turn.ReplyID == nil {
				entry.ExecutionID = turn.ExecutionID
				entry.TaskPlan = turn.VisiblePlan()
				entry.Steps = turn.Steps
			}
		} else {
			entry.Sources = turn.Sources
			entry.Citations = turn.Citations
			entry.ExecutionID = turn.ExecutionID
			entry.TaskPlan = turn.VisiblePlan()
			entry.Steps = turn.Steps
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func historyTurns(tx *gorm.DB, userName, sessionID string, messages []historyRow) (map[uint]model.ChatTurn, error) {
	var questionIDs, replyIDs []uint
	for _, message := range messages {
		if message.IsUser {
			questionIDs = append(questionIDs, message.ID)
		} else {
			replyIDs = append(replyIDs, message.ID)
		}
	}
	byMessage := make(map[uint]model.ChatTurn, len(messages))
	for _, lookup := range []struct {
		column string
		ids    []uint
	}{{"user_message_id", questionIDs}, {"reply_id", replyIDs}} {
		if len(lookup.ids) == 0 {
			continue
		}
		var turns []model.ChatTurn
		if err := tx.Select("request_id, user_message_id, reply_id, status, error_message, error_code, sources, citations, steps, execution_id, task_plan").
			Where("session_id = ? AND user_name = ?", sessionID, userName).
			Where(lookup.column+" IN ?", lookup.ids).Find(&turns).Error; err != nil {
			return nil, err
		}
		for _, turn := range turns {
			byMessage[turn.UserMessageID] = turn
			if turn.ReplyID != nil {
				byMessage[*turn.ReplyID] = turn
			}
		}
	}
	return byMessage, nil
}

func parseHistoryCursor(raw string) (uint, uint, error) {
	first, second, found := strings.Cut(raw, ":")
	turn, turnErr := strconv.ParseUint(first, 10, strconv.IntSize)
	message, messageErr := strconv.ParseUint(second, 10, strconv.IntSize)
	if !found || turnErr != nil || messageErr != nil || turn == 0 || message < turn ||
		strconv.FormatUint(turn, 10)+":"+strconv.FormatUint(message, 10) != raw {
		return 0, 0, ErrInvalidHistoryCursor
	}
	return uint(turn), uint(message), nil
}

func historyRows(tx *gorm.DB, userName, sessionID string) *gorm.DB {
	return tx.Table("messages AS m").Select("m.*, "+HistoryTurnOrder+" AS turn_id").
		Joins("LEFT JOIN chat_turns AS r ON r.reply_id = m.id AND r.session_id = m.session_id AND r.user_name = m.user_name").
		Where("m.session_id = ? AND m.user_name = ?", sessionID, userName)
}
