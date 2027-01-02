package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
)

type PrepareTurnInput = chat.PrepareTurnInput
type PreparedTurn = model.PreparedTurn
type TurnResultSnapshot = model.TurnResultSnapshot

// TurnStore 是问答事务的数据接口：准备问答、保存回答和记忆快照。
// 实现由数据层提供（`internal/data/mysql.ChatStore`），问答服务不直接持有数据库连接。
type TurnStore interface {
	RequestStop(context.Context, string, string, string) error
	MaintainTurn(context.Context, chat.Lease, bool) (bool, error)
	PrepareTurn(ctx context.Context, userName string, req PrepareTurnInput, prepared *PreparedTurn, imageExists func(owner, id string) error) (model.ChatTurn, model.Message, bool, error)
	ReadExecution(context.Context, string, string) (model.ChatTurn, error)
	ReadProgress(context.Context, string, string) (model.ChatTurn, error)
	ReadTurn(ctx context.Context, userName, requestID string) (model.ChatTurn, error)
	ReadTurnResult(ctx context.Context, userName, requestID string) (TurnResultSnapshot, error)
	SaveReply(ctx context.Context, userName, content string, status chat.TurnStatus, turn *model.ChatTurn, conversation *model.Session) error
	FailTurn(ctx context.Context, turn *model.ChatTurn, message string) error
	CheckTurnMemory(context.Context, *model.ChatTurn, uint64, []string) ([]string, error)
	SaveTurnMemorySnapshot(ctx context.Context, turn *model.ChatTurn, snapshot string, version int, revision uint64, groups []string) ([]string, error)
}
