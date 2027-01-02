package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

const documentMetadata = "id, file_name, size_bytes, uploaded_at, updated_at"

// Documents 是资料、段落和延迟清理的数据访问入口。
// 业务事务由调用方通过 WithTx 开启，业务服务不再直接持有 GORM 连接。
type Documents struct {
	db   *gorm.DB
	spec retrieval.Spec
}

func NewDocuments(db *gorm.DB) *Documents { return &Documents{db: db} }

// WithTx 在同一事务里执行多步资料操作；回调里的入口复用同一个事务。
func (d *Documents) WithTx(ctx context.Context, fn func(*Documents) error) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&Documents{db: tx, spec: d.spec})
	})
}

// with 绑定本次调用的上下文，并把统计归到资料分组。顺序不能颠倒：
// 先取分组值再 WithContext 会把分组留在旧上下文里。
func (d *Documents) with(ctx context.Context) *gorm.DB {
	return metrics.GroupQueries(d.db.WithContext(ctx), metrics.DBDocument)
}

// Owner 返回账号编号，读取资料时用来限定归属。
func (d *Documents) Owner(ctx context.Context, username string) (int64, error) {
	return AccountID(d.db.WithContext(ctx), username, false)
}

// List 按上传时间倒序返回账号的全部资料元数据。
func (d *Documents) List(ctx context.Context, owner int64) ([]model.Document, error) {
	var docs []model.Document
	err := d.with(ctx).Select(documentMetadata).Where("user_id = ?", owner).
		Order("uploaded_at DESC, id DESC").Find(&docs).Error
	return docs, err
}

// Read 读取一份资料的元数据和正文。
func (d *Documents) Read(ctx context.Context, owner int64, id uint) (model.Document, error) {
	var doc model.Document
	err := d.with(ctx).Where("user_id = ? AND id = ?", owner, id).Take(&doc).Error
	return doc, err
}

// usage 统计账号当前的文件数和合计字节数，用于上传前的资料库上限检查。
func (d *Documents) usage(ctx context.Context, owner int64) (files, bytes int, err error) {
	var usage struct{ Files, Bytes int }
	err = d.with(ctx).Model(&model.Document{}).Where("user_id = ?", owner).
		Select("COUNT(*) AS files, COALESCE(SUM(size_bytes), 0) AS bytes").Scan(&usage).Error
	return usage.Files, usage.Bytes, err
}

// Create 在事务里锁住账号、统计占用并写入资料和段落，段落编号由新资料的 ID 补齐。
// check 在统计之后执行，业务上限判断留在应用层；返回错误时整个事务回滚。
func (d *Documents) Create(ctx context.Context, username string, doc *model.Document, sections []model.DocumentSection, check func(files, bytes int) error) error {
	return d.WithTx(ctx, func(tx *Documents) error {
		owner, err := AccountID(tx.db.WithContext(ctx), username, true)
		if err != nil {
			return err
		}
		files, bytes, err := tx.usage(ctx, owner)
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(files, bytes); err != nil {
				return err
			}
		}
		doc.UserID = owner
		uploadedAt := time.Now()
		doc.UploadedAt = &uploadedAt
		query := tx.with(ctx)
		if err := query.Create(doc).Error; err != nil {
			return err
		}
		for i := range sections {
			sections[i].DocumentID = doc.ID
		}
		if err := query.CreateInBatches(&sections, 100).Error; err != nil {
			return err
		}
		if tx.spec.Version != "" {
			return createIndex(tx.db, tx.spec, *doc, len(sections))
		}
		return nil
	})
}

// Delete 软删除一份资料并清理已释放的文件，返回账号编号供调用方失效缓存。
// 资料不存在时返回 gorm.ErrRecordNotFound。
func (d *Documents) Delete(ctx context.Context, username string, id uint) (int64, error) {
	var owner int64
	err := d.WithTx(ctx, func(tx *Documents) error {
		var err error
		owner, err = AccountID(tx.db.WithContext(ctx), username, true)
		if err != nil {
			return err
		}
		if err := tx.deleteOwned(ctx, owner, id); err != nil {
			return err
		}
		if err := removeIndexes(tx.db, owner, id); err != nil {
			return err
		}
		return tx.purgeDeleted(ctx, username, owner)
	})
	return owner, err
}

func (d *Documents) deleteOwned(ctx context.Context, owner int64, id uint) error {
	result := d.with(ctx).Where("id = ? AND user_id = ?", id, owner).Delete(&model.Document{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Pinned 读取在途问答固定资料的元数据，包含已删除但尚未清理的文件。
func (d *Documents) Pinned(ctx context.Context, owner int64, ids []uint) ([]model.Document, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var docs []model.Document
	err := d.with(ctx).Unscoped().Select("id, file_name, size_bytes, updated_at, deleted_at").
		Where("user_id = ? AND id IN ? AND purged_at IS NULL", owner, ids).Order("id ASC").Find(&docs).Error
	if err == nil && len(docs) != len(ids) {
		err = errors.New("a pinned document is unavailable")
	}
	return docs, err
}

// ShortContent 只在关键词检索未命中时读取短文全文，超过 maxBytes 时返回空内容。
func (d *Documents) ShortContent(ctx context.Context, owner int64, id uint, maxBytes int) (string, error) {
	var doc model.Document
	err := d.with(ctx).Unscoped().
		Select("COALESCE(CASE WHEN OCTET_LENGTH(content) <= ? THEN content END, '') AS content", maxBytes).
		Where("user_id = ? AND id = ? AND purged_at IS NULL", owner, id).Take(&doc).Error
	return doc.Content, err
}
