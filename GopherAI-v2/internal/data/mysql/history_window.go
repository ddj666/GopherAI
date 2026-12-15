package mysql

import (
	"GopherAI/model"
	"context"
	"database/sql"
	"slices"
	"strconv"

	"gorm.io/gorm"
)

func (s *ChatStore) SavedHistoryWindow(ctx context.Context, userName, sessionID string, around uint, after string) (HistoryPage, error) {
	var turnID, messageID uint
	if after != "" {
		var err error
		turnID, messageID, err = parseHistoryCursor(after)
		if err != nil {
			return HistoryPage{}, err
		}
	}
	page := HistoryPage{History: []AutoHistoryMessage{}, TargetMessageID: around}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conversation model.Session
		if err := tx.Select("id", "history_version").Where("id = ? AND user_name = ?", sessionID, userName).Take(&conversation).Error; err != nil {
			return err
		}
		page.HistoryVersion = strconv.FormatUint(conversation.HistoryVersion, 10)
		if around == 0 {
			var rows []historyRow
			err := historyRows(tx, userName, sessionID).
				Where("("+HistoryTurnOrder+", m.id) > (?, ?)", turnID, messageID).
				Order(HistoryTurnOrder + " ASC, m.id ASC").Limit(historyPageSize + 1).Find(&rows).Error
			if err != nil {
				return err
			}
			rows, page.NextAfter = limitHistoryWindow(rows, historyPageSize)
			page.History, err = makeHistoryEntries(tx, userName, sessionID, rows)
			return err
		}

		var target historyRow
		if err := historyRows(tx, userName, sessionID).Where("m.id = ?", around).Take(&target).Error; err != nil {
			return err
		}
		var older, newer []historyRow
		const half = historyPageSize / 2
		if err := historyRows(tx, userName, sessionID).
			Where("("+HistoryTurnOrder+", m.id) < (?, ?)", target.TurnID, target.ID).
			Order(HistoryTurnOrder + " DESC, m.id DESC").Limit(half + 1).Find(&older).Error; err != nil {
			return err
		}
		if err := historyRows(tx, userName, sessionID).
			Where("("+HistoryTurnOrder+", m.id) >= (?, ?)", target.TurnID, target.ID).
			Order(HistoryTurnOrder + " ASC, m.id ASC").Limit(half + 1).Find(&newer).Error; err != nil {
			return err
		}
		older, page.NextBefore = limitHistoryWindow(older, half)
		newer, page.NextAfter = limitHistoryWindow(newer, half)
		slices.Reverse(older)
		var err error
		page.History, err = makeHistoryEntries(tx, userName, sessionID, append(older, newer...))
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}

func limitHistoryWindow(rows []historyRow, maxRows int) ([]historyRow, *string) {
	if len(rows) <= maxRows {
		return rows, nil
	}
	last := rows[maxRows-1]
	cursor := strconv.FormatUint(uint64(last.TurnID), 10) + ":" + strconv.FormatUint(uint64(last.ID), 10)
	return rows[:maxRows], &cursor
}
