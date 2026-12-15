package mysql

import (
	"GopherAI/model"
	"context"
	"time"

	"gorm.io/gorm"
)

func (d *Documents) deleted(ctx context.Context) *gorm.DB {
	return d.with(ctx).Unscoped().Model(&model.Document{}).Where("deleted_at IS NOT NULL AND purged_at IS NULL")
}

// PurgeReleased 清理账号下已释放的删除资料：正在执行的本轮仍引用的文件暂不清理。
func (d *Documents) PurgeReleased(ctx context.Context, username string) error {
	return d.WithTx(ctx, func(tx *Documents) error {
		owner, err := AccountID(tx.db.WithContext(ctx), username, true)
		if err != nil {
			return err
		}
		return tx.purgeDeleted(ctx, username, owner)
	})
}

// purgeDeleted 在同一事务里清理账号下已释放的删除资料，调用方已持有账号行锁。
func (d *Documents) purgeDeleted(ctx context.Context, username string, owner int64) error {
	var ids []uint
	if err := d.deleted(ctx).Where("user_id = ?", owner).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return err
	}
	var active []model.ChatTurn
	if err := d.with(ctx).Select("document_ids").Where("user_name = ? AND status = ?", username, model.ChatProcessing).
		Find(&active).Error; err != nil {
		return err
	}
	pinned := make(map[uint]bool)
	for _, turn := range active {
		for _, id := range turn.DocumentIDs {
			pinned[id] = true
		}
	}
	released := make([]uint, 0, len(ids))
	for _, id := range ids {
		if !pinned[id] {
			released = append(released, id)
		}
	}
	return d.purgeContent(ctx, released)
}

// PurgeAfterRestart 在启动时清理上次进程遗留的删除资料，此时没有在途问答。
func (d *Documents) PurgeAfterRestart(ctx context.Context) error {
	return d.WithTx(ctx, func(tx *Documents) error {
		var ids []uint
		if err := tx.deleted(ctx).Pluck("id", &ids).Error; err != nil {
			return err
		}
		return tx.purgeContent(ctx, ids)
	})
}

func (d *Documents) purgeContent(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	if err := d.with(ctx).Where("document_id IN ?", ids).Delete(&model.DocumentSection{}).Error; err != nil {
		return err
	}
	return d.with(ctx).Unscoped().Model(&model.Document{}).Where("id IN ?", ids).
		UpdateColumns(map[string]any{"content": "", "purged_at": time.Now()}).Error
}
