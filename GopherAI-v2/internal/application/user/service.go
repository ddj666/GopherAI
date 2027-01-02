package user

import (
	"GopherAI/common/code"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/model"
	"GopherAI/utils"
	"GopherAI/utils/myjwt"
	"context"
	"errors"
)

// Repository 是账号登录和身份校验需要的数据接口，由数据层实现。
type Repository interface {
	ID(context.Context, string) (int64, error)
	Credentials(ctx context.Context, username string) (model.User, error)
	Exists(ctx context.Context, username string) (bool, error)
}

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) ID(ctx context.Context, username string) (int64, error) {
	return s.repo.ID(ctx, username)
}

// Exists 供令牌中间件校验账号是否仍然存在。
func (s *Service) Exists(ctx context.Context, username string) (bool, error) {
	return s.repo.Exists(ctx, username)
}

// Login 校验账号密码并签发令牌；密码仍按现有规则比对。
func (s *Service) Login(ctx context.Context, username, password string) (string, code.Code) {
	account, err := s.repo.Credentials(ctx, username)
	if errors.Is(err, mysqlstore.ErrNotFound) {
		return "", code.CodeUserNotExist
	}
	if err != nil {
		return "", code.CodeServerBusy
	}
	if account.Password != utils.MD5(password) {
		return "", code.CodeInvalidPassword
	}
	token, err := myjwt.GenerateToken(account.ID, account.Username)
	if err != nil {
		return "", code.CodeServerBusy
	}
	return token, code.CodeSuccess
}
