package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/model"
	"encoding/json"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
)

// historyQuery 拼出按轮次键读取消息的基础查询：带上轮次编号和回复的来源记录，
// 只保留本会话、且所属轮次已完成的消息。
func historyQuery(db *gorm.DB, sessionID, userName string, before uint) *gorm.DB {
	db = metrics.GroupQueries(db, metrics.DBHistory)
	return db.Table("messages AS m").
		Select("m.*, "+HistoryTurnOrder+" AS turn_id, r.context_document_ids, COALESCE(r.tracked_documents, 0) AS tracked_documents").
		Joins("LEFT JOIN chat_turns AS t ON t.user_message_id = m.id").
		Joins("LEFT JOIN chat_turns AS r ON r.reply_id = m.id").
		Where("m.session_id = ? AND m.user_name = ?", sessionID, userName).
		Where("m.id < ?", before).
		Where("(t.request_id IS NULL OR t.status = ?) AND (r.request_id IS NULL OR r.status = ?)", model.ChatCompleted, model.ChatCompleted)
}

// recentTurnIDs 取当前问题之前最近指定数量的不同轮次的编号。
func recentTurnIDs(db *gorm.DB, sessionID, userName string, before uint, turns int) ([]uint, error) {
	var ids []uint
	err := historyQuery(db, sessionID, userName, before).
		Select("DISTINCT " + HistoryTurnOrder + " AS turn_id").
		Order("turn_id DESC").
		Limit(turns).
		Scan(&ids).Error
	return ids, err
}

func RecentPromptHistory(db *gorm.DB, sessionID, userName string, before uint, turns int) ([]model.PromptHistory, error) {
	ids, err := recentTurnIDs(db, sessionID, userName, before, turns)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var rows []model.PromptHistory
	err = historyQuery(db, sessionID, userName, before).
		Where(HistoryTurnOrder+" IN ?", ids).
		Order(HistoryTurnOrder + " DESC, m.id DESC").Find(&rows).Error
	return rows, err
}

func OverflowPromptRows(db *gorm.DB, userName, sessionID string, after, before, questionID uint, limit int, newest bool) ([]model.PromptHistory, error) {
	order := HistoryTurnOrder + " ASC, m.id ASC"
	if newest {
		order = HistoryTurnOrder + " DESC, m.id DESC"
	}
	var rows []model.PromptHistory
	err := historyQuery(db, sessionID, userName, questionID).
		Where(HistoryTurnOrder+" > ? AND "+HistoryTurnOrder+" < ?", after, before).
		Order(order).Limit(limit).Find(&rows).Error
	return rows, err
}

// loadTurnRows 按轮次键读取某一轮的已完成消息；questionID 限定只能读当前问题之前的轮次。
func PromptTurnRows(db *gorm.DB, userName, sessionID string, questionID, turnID uint) ([]model.PromptHistory, error) {
	query := historyQuery(db, sessionID, userName, questionID).
		Where(HistoryTurnOrder+" = ?", turnID)
	var rows []model.PromptHistory
	err := query.Order("m.id ASC").Find(&rows).Error
	return rows, err
}

// resolveTurnOrdinal 把 1-based 的「第几轮」序号解析成会话内的轮次键。
// 序号按当前问题之前的已完成轮次从旧到新计数。
func ResolvePromptTurnOrdinal(db *gorm.DB, userName, sessionID string, questionID, ordinal uint) (uint, error) {
	if ordinal == 0 || ordinal >= questionID || ordinal-1 > uint(^uint(0)>>1) {
		return 0, nil
	}
	query := historyQuery(db, sessionID, userName, questionID)
	var ids []uint
	err := query.
		Select("DISTINCT " + HistoryTurnOrder + " AS turn_id").
		Order("turn_id ASC").
		Limit(1).
		Offset(int(ordinal - 1)).
		Scan(&ids).Error
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return ids[0], nil
}

func SearchPromptHistory(db *gorm.DB, owner, sessionID string, before, expandBefore uint, allowed []uint, fields []string) ([]model.PromptHistory, error) {
	conditions := make([]string, 0, len(fields))
	scores := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields))
	for _, field := range fields {
		const contains = "m.content LIKE ? ESCAPE '!'"
		conditions = append(conditions, contains)
		scores = append(scores, "CASE WHEN "+contains+" THEN 1 ELSE 0 END")
		args = append(args, HistoryContains(field))
	}
	allowedJSON, err := json.Marshal(append([]uint{}, allowed...))
	if err != nil {
		return nil, err
	}
	var rows []model.PromptHistory
	err = historyQuery(db, sessionID, owner, before).
		Where(HistoryTurnOrder+" < ?", min(before, expandBefore)).
		Where("(m.is_user OR (r.tracked_documents = 1 AND (r.context_document_ids IS NULL OR "+
			"JSON_TYPE(r.context_document_ids) = 'NULL' OR JSON_CONTAINS(?, r.context_document_ids) = 1)))", string(allowedJSON)).
		Where("("+strings.Join(conditions, " OR ")+")", args...).
		Clauses(clause.OrderBy{Expression: clause.Expr{
			SQL: "(" + strings.Join(scores, " + ") + ") DESC, " + HistoryTurnOrder + " DESC, m.id DESC", Vars: args,
		}}).
		Limit(30).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
