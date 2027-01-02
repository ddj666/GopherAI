package mysql

import (
	"GopherAI/model"
	"gorm.io/gorm"
)

// AdvanceHistoryVersion runs in the same transaction as the history mutation.
func AdvanceHistoryVersion(tx *gorm.DB, sessionID string) (uint64, error) {
	return advanceHistoryVersion(tx, sessionID, nil)
}
func advanceHistoryVersion(tx *gorm.DB, sessionID string, timing *saveTiming) (uint64, error) {
	target := tx.Model(&model.Session{}).Where("id = ?", sessionID)
	if err := target.UpdateColumn("history_version", gorm.Expr("history_version + 1")).Error; err != nil {
		return 0, err
	}
	if timing != nil {
		timing.next(&timing.SessionRead)
	}
	var row model.Session
	err := tx.Select("history_version").Where("id = ?", sessionID).Take(&row).Error
	return row.HistoryVersion, err
}
