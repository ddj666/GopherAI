package mysql

import (
	"GopherAI/model"
	"context"
	"gorm.io/gorm"
)

// Only active documents are readable from the public preview. Do not use the
// pinned retrieval cache, which deliberately retains deleted documents.
func (d *Documents) SectionContext(ctx context.Context, owner int64, doc, section uint, radius int) (string, []model.DocumentSection, error) {
	var rows []struct {
		model.DocumentSection
		FileName string
	}
	err := d.with(ctx).Table("document_sections AS target").
		Select("s.id,s.position,s.document_id,s.heading,s.start_line,s.end_line,s.text,d.file_name").
		Joins("JOIN documents d ON d.id=target.document_id").
		Joins("JOIN document_sections s ON s.document_id=target.document_id AND s.position BETWEEN target.position-? AND target.position+?", radius, radius).
		Where("target.id=? AND target.document_id=? AND d.user_id=? AND d.deleted_at IS NULL AND d.purged_at IS NULL", section, doc, owner).
		Order("s.position").Limit(2*radius + 1).Find(&rows).Error
	if err != nil {
		return "", nil, err
	}
	if len(rows) == 0 {
		return "", nil, gorm.ErrRecordNotFound
	}
	items := make([]model.DocumentSection, len(rows))
	for n, row := range rows {
		items[n] = row.DocumentSection
	}
	return rows[0].FileName, items, nil
}
