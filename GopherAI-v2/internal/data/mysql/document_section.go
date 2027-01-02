package mysql

import (
	"GopherAI/model"
	"context"
	"time"
)

// Sections 一次读取若干资料的段落，并返回每份资料当前是否仍然有效。
// 已删除但未清理的资料仍可读，供在途问答使用。
func (d *Documents) Sections(ctx context.Context, owner int64, ids []uint) (map[uint][]model.DocumentSection, map[uint]bool, error) {
	if len(ids) == 0 {
		return map[uint][]model.DocumentSection{}, map[uint]bool{}, nil
	}
	var rows []struct {
		model.DocumentSection
		DocumentDeletedAt *time.Time
	}
	err := d.with(ctx).Table("document_sections AS s").
		Select("s.id, s.document_id, s.position, s.heading, s.start_line, s.end_line, s.text, d.deleted_at AS document_deleted_at").
		Joins("JOIN documents AS d ON d.id = s.document_id").
		Where("d.user_id = ? AND d.purged_at IS NULL AND s.document_id IN ?", owner, ids).
		Order("s.document_id, s.position").Find(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	sections := make(map[uint][]model.DocumentSection, len(ids))
	active := make(map[uint]bool, len(ids))
	for _, row := range rows {
		id := row.DocumentID
		sections[id] = append(sections[id], row.DocumentSection)
		active[id] = row.DocumentDeletedAt == nil
	}
	return sections, active, nil
}
