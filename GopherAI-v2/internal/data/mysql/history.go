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
	CheckVersion        bool
	Since               uint64
	FirstTurn, LastTurn uint
}

type HistoryPage struct {
	Unchanged       bool                 `json:"unchanged,omitempty"`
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
		version, err := loadHistoryVersion(tx, userName, sessionID)
		if err != nil {
			return err
		}
		page.HistoryVersion = strconv.FormatUint(version, 10)
		// Opt in only after the owner check, in the same read view as the full page.
		if before == nil && refresh != nil && refresh.CheckVersion && refresh.Since != 0 && refresh.Since == version {
			page.Unchanged = true
			return nil
		}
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
		messages, page.NextBefore = limitHistoryWindow(messages, historyPageSize)
		slices.Reverse(messages)

		var changed []historyRow
		if refresh != nil && refresh.Since != version {
			var err error
			if refresh.Since > version {
				page.ChangesOverflow = true
			} else {
				changed, page.ChangesOverflow, err = changedHistoryRows(tx, userName, sessionID, refresh)
				if err != nil {
					return err
				}
			}
		}
		return page.populate(tx, userName, sessionID, messages, changed)
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}

func changedHistoryRows(tx *gorm.DB, userName, sessionID string, refresh *HistoryRefresh) ([]historyRow, bool, error) {
	const limit = 75
	var changes []model.ChatTurn
	if err := tx.Select("user_message_id", "reply_id").Where(
		"session_id = ? AND user_name = ? AND history_version > ? AND user_message_id BETWEEN ? AND ?",
		sessionID, userName, refresh.Since, refresh.FirstTurn, refresh.LastTurn).Limit(limit + 1).Find(&changes).Error; err != nil {
		return nil, false, err
	}
	if len(changes) > limit || len(changes) == 0 {
		return nil, len(changes) > limit, nil
	}
	ids := make([]uint, 0, len(changes)*2)
	for _, turn := range changes {
		ids = append(ids, turn.UserMessageID)
		if turn.ReplyID != nil {
			ids = append(ids, *turn.ReplyID)
		}
	}
	var rows []historyRow
	err := historyRows(tx, userName, sessionID).Where("m.id IN ?", ids).Find(&rows).Error
	return rows, false, err
}

// Keep the two response groups independent while sharing one scoped metadata read.
func (page *HistoryPage) populate(tx *gorm.DB, userName, sessionID string, messages, changed []historyRow) error {
	turns, err := historyTurns(tx, userName, sessionID, messages, changed)
	if err != nil {
		return err
	}
	page.History = makeHistoryEntries(messages, turns)
	if len(changed) > 0 {
		page.Changed = makeHistoryEntries(changed, turns)
	}
	return nil
}

func makeHistoryEntries(messages []historyRow, turns map[uint]model.ChatTurn) []AutoHistoryMessage {
	entries := make([]AutoHistoryMessage, 0, len(messages))
	for _, message := range messages {
		turn := turns[message.TurnID]
		if (message.IsUser && message.ID != turn.UserMessageID) ||
			(!message.IsUser && (turn.ReplyID == nil || message.ID != *turn.ReplyID)) {
			turn = model.ChatTurn{}
		}
		entry := AutoHistoryMessage{
			History: model.History{
				IsUser: message.IsUser, Content: message.Content,
				ImageID: message.ImageID, ImageDimensions: message.ImageDimensions,
			},
			ID: message.ID, TurnID: message.TurnID, RequestID: turn.RequestID, Status: turn.Status, ExecutionID: turn.ExecutionID,
		}
		if message.IsUser {
			entry.Error = turn.ErrorMessage
			entry.ErrorCode = chat.FailureCode(turn.ErrorCode, turn.ErrorMessage)
			if turn.ReplyID == nil {
				entry.TaskPlan = turn.VisiblePlan()
				entry.Steps = turn.Steps
			}
		} else {
			entry.Sources = turn.Sources
			entry.Citations = turn.Citations
			entry.TaskPlan = turn.VisiblePlan()
			entry.Steps = turn.Steps
		}
		entries = append(entries, entry)
	}
	return entries
}

func collectHistoryTurnIDs(groups ...[]historyRow) []uint {
	seen := make(map[uint]bool)
	var ids []uint
	for _, messages := range groups {
		for _, m := range messages {
			// Unlinked external replies have no joined user message.
			if m.TurnID == 0 || (!m.IsUser && m.TurnID == m.ID) || seen[m.TurnID] {
				continue
			}
			seen[m.TurnID] = true
			ids = append(ids, m.TurnID)
		}
	}
	return ids
}

func historyTurns(tx *gorm.DB, userName, sessionID string, groups ...[]historyRow) (map[uint]model.ChatTurn, error) {
	ids := collectHistoryTurnIDs(groups...)
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.ChatTurn
	if err := tx.Select("request_id, user_message_id, reply_id, status, error_message, error_code, sources, citations, steps, execution_id, task_plan").
		Where("session_id = ? AND user_name = ? AND user_message_id IN ?", sessionID, userName, ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	byTurn := make(map[uint]model.ChatTurn, len(rows))
	for _, row := range rows {
		byTurn[row.UserMessageID] = row
	}
	return byTurn, nil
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

func loadHistoryVersion(tx *gorm.DB, userName, sessionID string) (uint64, error) {
	var conversation model.Session
	err := tx.Select("id", "history_version").Where("id = ? AND user_name = ?", sessionID, userName).Take(&conversation).Error
	return conversation.HistoryVersion, err
}
