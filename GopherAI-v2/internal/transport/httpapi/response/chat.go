package response

import (
	chatapp "GopherAI/internal/application/chat"
	historyapp "GopherAI/internal/application/history"
	sessionapp "GopherAI/internal/application/session"
	memorypolicy "GopherAI/internal/domain/memory"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ChatError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "聊天服务暂时不可用，请稍后重试。"
	switch {
	case errors.Is(err, memorypolicy.ErrInvalidMemory), errors.Is(err, historyapp.ErrInvalidHistorySearch),
		errors.Is(err, chatapp.ErrInvalidAutoRequest), errors.Is(err, sessionapp.ErrInvalidDocumentScope),
		errors.Is(err, historyapp.ErrInvalidHistoryCursor), errors.Is(err, sessionapp.ErrInvalidSessionCursor),
		errors.Is(err, sessionapp.ErrInvalidSessionTitle):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, memorypolicy.ErrMemoryLimit), errors.Is(err, chatapp.ErrTurnConflict), errors.Is(err, chatapp.ErrSessionBusy):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, chatapp.ErrRetryNotFound), errors.Is(err, chatapp.ErrImageNotFound), errors.Is(err, sessionapp.ErrSessionNotFound):
		status, message = http.StatusNotFound, err.Error()
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, message = http.StatusNotFound, "没有找到对应的会话或发送记录。"
	}
	c.JSON(status, gin.H{"status_msg": message})
}
