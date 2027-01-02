package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func AccountID(tx *gorm.DB, username string, lock bool) (int64, error) {
	var user model.User
	query := metrics.GroupQueries(tx, metrics.DBOwnership).Select("id").Where("username = ?", username)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.Take(&user).Error
	return user.ID, err
}
