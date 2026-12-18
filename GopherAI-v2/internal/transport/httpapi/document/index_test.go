package document

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	app "GopherAI/internal/application/document"
	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type indexFixture struct{ app.Repository }

func (indexFixture) Owner(context.Context, string) (int64, error) { return 17, nil }
func (indexFixture) List(context.Context, int64) ([]model.Document, error) {
	return []model.Document{{ID: 3}, {ID: 4}}, nil
}
func (indexFixture) Statuses(context.Context, int64, []uint) ([]model.DocumentVectorIndex, error) {
	return []model.DocumentVectorIndex{{DocumentID: 3, Status: "failed", LastError: "private", TotalSections: 7, IndexedSections: 2}}, nil
}
func (indexFixture) Reindex(_ context.Context, owner int64, id uint) error {
	if owner != 17 || id == 5 {
		return gorm.ErrRecordNotFound
	}
	if id != 3 {
		return retrieval.ErrStale
	}
	return nil
}
func TestIndexContract(t *testing.T) {
	repo := indexFixture{}
	service := app.NewService(repo)
	service.SetIndex(repo, true)
	h := NewHandler(service)
	router := gin.New()
	router.GET("/documents", h.List)
	router.POST("/documents/:id/reindex", h.Reindex)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/documents", nil))
	body := w.Body.String()
	if w.Code != 200 || strings.Contains(body, "private") || !strings.Contains(body, `"status":"lexical"`) || !strings.Contains(body, `"status":"failed","indexedSections":2,"totalSections":7,"canRetry":true`) {
		t.Fatal(body)
	}
	for id, code := range map[string]int{"3": 202, "4": 409, "5": 404, "abc": 404} {
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/documents/"+id+"/reindex", nil))
		if w.Code != code {
			t.Fatal(id, w.Code)
		}
	}
}
