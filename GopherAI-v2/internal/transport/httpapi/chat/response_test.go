package chat

import (
	"GopherAI/internal/application/chat"
	"GopherAI/model"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDoneCarriesSavedLengthAndCount(t *testing.T) {
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	id := uint(8)
	writeResult(ctx, true, chat.AutoResult{RequestID: "r", SessionID: "s", ExecutionID: "e", ReplyID: &id, Status: model.ChatCompleted, Content: "杭州"}, 2)
	head, data, ok := strings.Cut(rec.Body.String(), "\ndata: ")
	var end struct {
		ExecutionID                       string
		ReplyID, DeltaCount, ContentBytes int
	}
	if !ok || head != "event: done" || json.Unmarshal([]byte(data), &end) != nil || end.ExecutionID != "e" || end.ReplyID != 8 || end.DeltaCount != 2 || end.ContentBytes != 6 {
		t.Fatal(rec.Body.String())
	}
}
