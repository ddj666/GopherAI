package mysql

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"

	"gorm.io/gorm"
)

var ErrHistoryTargetNotFound = errors.New("目标历史消息已不存在。")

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
		version, err := loadHistoryVersion(tx, userName, sessionID)
		if err != nil {
			return err
		}
		page.HistoryVersion = strconv.FormatUint(version, 10)
		if around == 0 {
			var rows []historyRow
			err := historyRows(tx, userName, sessionID).
				Where("("+HistoryTurnOrder+", m.id) > (?, ?)", turnID, messageID).
				Order(HistoryTurnOrder + " ASC, m.id ASC").Limit(historyPageSize + 1).Find(&rows).Error
			if err != nil {
				return err
			}
			rows, page.NextAfter = limitHistoryWindow(rows, historyPageSize)
			return page.populate(tx, userName, sessionID, rows, nil)
		}

		var target historyRow
		if err := historyRows(tx, userName, sessionID).Where("m.id = ?", around).Take(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrHistoryTargetNotFound
			}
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
		return page.populate(tx, userName, sessionID, append(older, newer...), nil)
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
