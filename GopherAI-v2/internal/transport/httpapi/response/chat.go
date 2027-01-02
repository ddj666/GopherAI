package response

import (
	chatapp "GopherAI/internal/application/chat"
	historyapp "GopherAI/internal/application/history"
	sessionapp "GopherAI/internal/application/session"
	"GopherAI/internal/domain/chat"
	memorypolicy "GopherAI/internal/domain/memory"
	"GopherAI/internal/domain/storage"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ChatError(c *gin.Context, err error) {
	var conflict *sessionapp.ScopeConflict
	if errors.As(err, &conflict) {
		c.JSON(http.StatusConflict, gin.H{"errorCode": "document_scope_conflict", "status_msg": conflict.Error(), "currentScopeVersion": strconv.FormatUint(conflict.Version, 10)})
		return
	}
	status := http.StatusInternalServerError
	message := "聊天服务暂时不可用，请稍后重试。"
	switch {
	case errors.Is(err, historyapp.ErrHistoryTargetNotFound):
		c.JSON(http.StatusNotFound, gin.H{"errorCode": "history_target_not_found", "status_msg": err.Error()})
		return
	case errors.Is(err, chat.ErrResultInconsistent):
		c.JSON(http.StatusInternalServerError, gin.H{"status_msg": chat.ErrResultInconsistent.Error(), "errorCode": "result_inconsistent"})
		return
	case errors.Is(err, chat.ErrAccountBusy):
		c.JSON(http.StatusTooManyRequests, gin.H{"status_msg": chat.ErrAccountBusy.Error(), "errorCode": "account_busy"})
		return
	case errors.Is(err, storage.ErrTemporary):
		c.JSON(http.StatusServiceUnavailable, gin.H{"status_msg": message, "errorCode": "storage_unavailable"})
		return
	case errors.Is(err, chat.ErrExecutionConflict):
		c.JSON(http.StatusConflict, gin.H{"status_msg": err.Error(), "errorCode": "execution_conflict"})
		return
	case errors.Is(err, chatapp.ErrUnconfirmed):
		c.JSON(http.StatusServiceUnavailable, gin.H{"status_msg": err.Error(), "errorCode": chat.ResultUnconfirmed})
		return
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
	body := gin.H{"status_msg": message}
	switch {
	case errors.Is(err, chatapp.ErrImageNotFound):
		body["errorCode"] = chat.ImageMissing
	case errors.Is(err, chatapp.ErrSessionBusy):
		body["errorCode"] = "session_busy"
	case errors.Is(err, sessionapp.ErrInvalidDocumentScope):
		body["errorCode"] = "invalid_document_scope"
	case errors.Is(err, chatapp.ErrTurnConflict):
		body["errorCode"] = "turn_conflict"
	case errors.Is(err, chatapp.ErrInvalidAutoRequest):
		body["errorCode"] = "invalid_request"
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, chatapp.ErrRetryNotFound):
		body["errorCode"] = "request_not_found"
	}
	c.JSON(status, body)
}
