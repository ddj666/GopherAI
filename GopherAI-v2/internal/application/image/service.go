package image

import (
	"GopherAI/common/chatimage"
	"GopherAI/internal/agent/history"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/domain/identity"
	"GopherAI/model"

	"context"
	"errors"
	"log"
	"os"
	"time"
)

var errDescription = errors.New("没有这张图片的描述。")

// Store 是历史图片和图片资产的数据接口，由数据层实现。
type Store interface {
	ReadHistoryImage(ctx context.Context, owner, sessionID, imageID string, before uint) (uint, error)
	ReadImageAsset(ctx context.Context, owner, imageID string) (model.ImageAsset, error)
	SaveImageAsset(ctx context.Context, asset model.ImageAsset) error
}

// Service 查询历史图片的客观描述，缺少时用视觉模型生成并落库。
type Service struct {
	store    Store
	describe func(context.Context, string) (string, error)
}

func NewService(store Store, describe func(context.Context, string) (string, error)) *Service {
	return &Service{store: store, describe: describe}
}

// Describe 查询图片资产描述；没有时用视觉模型生成并落库。
// 图片必须属于原问题之前本会话内已完成的历史。
func (s *Service) Describe(ctx context.Context, scope history.Scope, imageID string) (string, error) {
	return s.DescribeForTurn(ctx, scope, imageID, true)
}

// DescribeForTurn permits authorized cached descriptions even when new external calls are disabled.
func (s *Service) DescribeForTurn(ctx context.Context, scope history.Scope, imageID string, allowRemote bool) (string, error) {
	if !identity.IsUUID(imageID) {
		return "", errDescription
	}
	userName := scope.UserName
	origin, err := s.store.ReadHistoryImage(ctx, userName, scope.SessionID, imageID, scope.QuestionID)
	if errors.Is(err, mysqlstore.ErrNotFound) {
		return "", errDescription
	}
	if err != nil {
		return "", err
	}
	asset, err := s.store.ReadImageAsset(ctx, userName, imageID)
	if err == nil && asset.Description != "" {
		return asset.Description, nil
	}
	if err != nil && !errors.Is(err, mysqlstore.ErrNotFound) {
		return "", err
	}
	if !allowRemote {
		return "", errDescription
	}
	dataURL, err := chatimage.DataURL(userName, imageID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errDescription
		}
		return "", err
	}
	descCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	description, err := s.describe(descCtx, dataURL)
	cancel()
	if err != nil {
		log.Printf("describe image=%s: %v", imageID, err)
		return "", errDescription
	}
	asset = model.ImageAsset{ImageID: imageID, UserName: userName, Description: description, TurnID: origin}
	if err := s.store.SaveImageAsset(ctx, asset); err != nil {
		log.Printf("save image asset=%s: %v", imageID, err)
	}
	return description, nil
}
