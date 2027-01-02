package chat

import (
	chatapp "GopherAI/internal/application/chat"
	"GopherAI/model"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *eventStream) writeResult(started bool, result chatapp.AutoResult) error {
	c := s.c
	if started {
		if result.Status == model.ChatStopped {
			return s.write("stopped", result)
		} else if result.Status == model.ChatFailed {
			return s.write("error", result)
		} else if result.Status == model.ChatCompleted && result.ReplyID != nil {
			return s.write("done", gin.H{
				"sessionId": result.SessionID, "sessionTitle": result.SessionTitle, "requestId": result.RequestID,
				"sessionUpdatedAt": result.SessionUpdatedAt,
				"deltaCount":       s.count, "contentBytes": len(result.Content),
				"replyId": result.ReplyID, "sources": result.Sources, "citations": result.Citations,
				"steps": result.Steps, "taskPlan": result.TaskPlan, "executionId": result.ExecutionID,
			})
		}
		return nil
	}
	switch result.Status {
	case model.ChatFailed:
		c.JSON(http.StatusBadGateway, result)
	case model.ChatProcessing:
		c.JSON(http.StatusAccepted, result)
	default:
		c.JSON(http.StatusOK, result)
	}
	return nil
}
