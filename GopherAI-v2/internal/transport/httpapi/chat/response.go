package chat

import (
	chatapp "GopherAI/internal/application/chat"
	"GopherAI/model"
	"net/http"

	"github.com/gin-gonic/gin"
)

func writeResult(c *gin.Context, started bool, result chatapp.AutoResult, deltaCount int) {
	if started {
		if result.Status == model.ChatStopped {
			_ = writeAutoEvent(c, "stopped", result)
		} else if result.Status == model.ChatFailed {
			_ = writeAutoEvent(c, "error", result)
		} else if result.Status == model.ChatCompleted && result.ReplyID != nil {
			_ = writeAutoEvent(c, "done", gin.H{
				"sessionId": result.SessionID, "sessionTitle": result.SessionTitle, "requestId": result.RequestID,
				"sessionUpdatedAt": result.SessionUpdatedAt,
				"deltaCount":       deltaCount, "contentBytes": len(result.Content),
				"replyId": result.ReplyID, "sources": result.Sources, "citations": result.Citations,
				"steps": result.Steps, "taskPlan": result.TaskPlan, "executionId": result.ExecutionID,
			})
		}
		return
	}
	switch result.Status {
	case model.ChatFailed:
		c.JSON(http.StatusBadGateway, result)
	case model.ChatProcessing:
		c.JSON(http.StatusAccepted, result)
	default:
		c.JSON(http.StatusOK, result)
	}
}
