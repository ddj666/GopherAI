package mysql

import (
	"GopherAI/model"
	"errors"
	"gorm.io/gorm"
	"testing"
)

func TestV233SectionPreview(t *testing.T) {
	db := openTestDB(t)
	if err := db.AutoMigrate(&model.Document{}, &model.DocumentSection{}); err != nil {
		t.Fatal(err)
	}
	d := model.Document{UserID: 778, FileName: "long.txt"}
	if err := db.Create(&d).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Where("document_id=?", d.ID).Delete(&model.DocumentSection{}); db.Unscoped().Delete(&d) })
	sections := make([]model.DocumentSection, 5)
	for i := range sections {
		sections[i] = model.DocumentSection{DocumentID: d.ID, Position: i, StartLine: 1, EndLine: 1, Text: "重复"}
	}
	if err := db.Create(&sections).Error; err != nil {
		t.Fatal(err)
	}
	store := NewDocuments(db)
	for i, want := range []int{2, 3, 3, 3, 2} {
		name, rows, err := store.SectionContext(t.Context(), d.UserID, d.ID, sections[i].ID, 1)
		if err != nil || name != d.FileName || len(rows) != want || rows[0].Position != max(0, i-1) {
			t.Fatal(i, err, rows)
		}
	}
	reject := func(owner int64, doc uint) {
		_, _, e := store.SectionContext(t.Context(), owner, doc, sections[0].ID, 1)
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			t.Fatal("unexpected access", e)
		}
	}
	reject(d.UserID+1, d.ID)
	reject(d.UserID, d.ID+1)
	if err := db.Delete(&d).Error; err != nil {
		t.Fatal(err)
	}
	reject(d.UserID, d.ID)
}
