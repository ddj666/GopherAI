package mysql

import (
	"GopherAI/model"
	"context"
	"errors"

	"gorm.io/gorm"
)

// UserStore 是账号登录和身份校验的数据入口。
type UserStore struct{ db *gorm.DB }

func NewUserStore(db *gorm.DB) *UserStore { return &UserStore{db: db} }

// Credentials 读取账号的登录信息；找不到账号时返回 ErrNotFound。
func (s *UserStore) Credentials(ctx context.Context, username string) (model.User, error) {
	var account model.User
	err := s.db.WithContext(ctx).Where("username = ?", username).Take(&account).Error
	return account, err
}

func (s *UserStore) ID(ctx context.Context, username string) (int64, error) {
	return AccountID(s.db.WithContext(ctx), username, false)
}

// Exists 判断账号是否存在，供令牌校验使用。
func (s *UserStore) Exists(ctx context.Context, username string) (bool, error) {
	_, err := AccountID(s.db.WithContext(ctx), username, false)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
