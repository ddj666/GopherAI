package chat

import (
	"context"
	"errors"
	"fmt"

	agentmemory "GopherAI/internal/agent/memory"
	"GopherAI/internal/domain/storage"
	"GopherAI/model"
)

// 快照写入失败时最多补试一次，避免临时数据库错误直接让这一轮回答失败。
const snapshotWriteAttempts = 2

func (service *Service) prepareMemory(ctx context.Context, turn *model.ChatTurn, selection agentmemory.Selection, persist bool) (agentmemory.Selection, error) {
	if persist {
		return service.saveMemorySnapshot(ctx, turn, selection)
	}
	removed, err := service.store.CheckTurnMemory(ctx, turn, selection.Revision, selection.Groups())
	if err != nil {
		return agentmemory.Selection{}, err
	}
	return selection.Without(removed), nil
}

// saveMemorySnapshot 在模型调用前保存本轮实际注入的记忆，并返回保存后实际生效的记忆。
// 快照必须落库后才开始正式回答：写入失败时本轮不调用模型，由调用方按失败处理并允许重试。
// 保存前发现记忆已被删除时，快照和返回值都不再包含对应事项。
func (service *Service) saveMemorySnapshot(ctx context.Context, turn *model.ChatTurn, selection agentmemory.Selection) (agentmemory.Selection, error) {
	snapshot := selection.Snapshot().Encode()
	if snapshot == "" {
		return selection, errors.New("保存本轮记忆快照失败：无法序列化本轮记忆")
	}
	var removed []string
	var err error
	for attempt := 0; attempt < snapshotWriteAttempts; attempt++ {
		removed, err = service.store.SaveTurnMemorySnapshot(ctx, turn, snapshot, agentmemory.SnapshotVersion, selection.Revision, selection.Groups())
		if err == nil {
			return selection.Without(removed), nil
		}
		if !retryableSnapshotError(err) {
			break
		}
	}
	return selection, fmt.Errorf("保存本轮记忆快照失败：%w", err)
}

// retryableSnapshotError 判断快照写入失败是否属于可以立即补试的临时存储错误。
// 具体数据库错误由数据层统一转换；取消、超时和执行编号冲突交给调用方处理。
func retryableSnapshotError(err error) bool {
	return err != nil && errors.Is(err, storage.ErrTemporary)
}
