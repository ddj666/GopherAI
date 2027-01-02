package document

import (
	"GopherAI/model"
	"context"
)

// Repository 是文档服务需要的数据访问能力，由数据层实现（`internal/data/mysql.Documents`）。
// 事务、账号归属和资料占用统计都在实现里完成，业务服务不直接执行 SQL。
type Repository interface {
	// Owner 返回账号编号，其他读取都按这个编号限定资料归属。
	Owner(ctx context.Context, username string) (int64, error)

	SectionContext(context.Context, int64, uint, uint, int) (string, []model.DocumentSection, error)
	List(ctx context.Context, owner int64) ([]model.Document, error)
	Read(ctx context.Context, owner int64, id uint) (model.Document, error)

	// Create 在同一事务里锁住账号、统计占用并写入资料和段落。
	// check 在统计完成后执行，用来把业务上限判断留在应用层；返回错误即回滚。
	Create(ctx context.Context, username string, doc *model.Document, sections []model.DocumentSection, check func(files, bytes int) error) error

	// Delete 软删除资料并清理已释放的文件，返回账号编号供段落缓存失效使用。
	Delete(ctx context.Context, username string, id uint) (int64, error)

	// PurgeReleased 清理账号下已释放的删除资料，在途问答仍引用的文件保留。
	PurgeReleased(ctx context.Context, username string) error
	PurgeAfterRestart(ctx context.Context) error

	// Pinned 读取在途问答固定的资料元数据，包含已删除但尚未清理的文件。
	Pinned(ctx context.Context, owner int64, ids []uint) ([]model.Document, error)
	// Sections 一次读取多份资料的段落，并返回每份资料当前是否仍然有效。
	Sections(ctx context.Context, owner int64, ids []uint) (map[uint][]model.DocumentSection, map[uint]bool, error)
	// ShortContent 只在关键词检索未命中时读取短文全文。
	ShortContent(ctx context.Context, owner int64, id uint, maxBytes int) (string, error)
}
