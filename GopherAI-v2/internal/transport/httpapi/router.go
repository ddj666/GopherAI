package httpapi

import (
	"GopherAI/internal/transport/httpapi/chat"
	"GopherAI/internal/transport/httpapi/document"
	"GopherAI/internal/transport/httpapi/image"
	"GopherAI/internal/transport/httpapi/memory"
	"GopherAI/internal/transport/httpapi/middleware"
	"GopherAI/internal/transport/httpapi/session"
	"GopherAI/internal/transport/httpapi/user"
	"context"

	"github.com/gin-gonic/gin"
)

type Handlers struct {
	Chat       *chat.Handler
	Session    *session.Handler
	Memory     *memory.Handler
	Document   *document.Handler
	Image      *image.Handler
	User       *user.Handler
	UserExists func(context.Context, string) (bool, error)
}

func NewRouter(h Handlers) *gin.Engine {
	r := gin.New()
	r.Use(middleware.StripQueryToken, gin.LoggerWithConfig(gin.LoggerConfig{
		SkipPaths: []string{"/api/v1/AI/chat/search"},
	}), gin.Recovery())

	api := r.Group("/api/v1")
	api.POST("/user/login", h.User.Login)
	auth := middleware.Auth(h.UserExists)
	api.GET("/user/me", auth, h.User.Me)
	chats := api.Group("/AI/chat", auth)
	chats.GET("/search", h.Session.SearchHistory)
	chats.GET("/sessions", h.Session.GetUserSessionsByUserName)
	chats.PATCH("/sessions/:id", h.Session.RenameSession)
	chats.GET("/sessions/:id/messages", h.Session.GetSavedHistory)
	chats.GET("/sessions/:id/memories", h.Memory.ListMemories)
	chats.POST("/sessions/:id/memories", h.Memory.SaveMemory)
	chats.PATCH("/sessions/:id/memories/:memoryId", h.Memory.SaveMemory)
	chats.DELETE("/sessions/:id/memories/:memoryId", h.Memory.DeleteMemory)
	chats.GET("/sessions/:id/document-scope", h.Session.GetDocumentScope)
	chats.PUT("/sessions/:id/document-scope", h.Session.SaveDocumentScope)
	chats.GET("/requests/:id/execution", h.Chat.GetExecution)
	chats.GET("/requests/:id/progress", h.Chat.GetProgress)
	chats.GET("/requests/:id", h.Chat.GetAutoResult)
	chats.POST("/requests/:id/stop", h.Chat.StopAuto)
	chats.POST("/auto", h.Chat.SendAuto)
	chats.POST("/auto/stream", h.Chat.StreamAuto)
	chats.POST("/images", h.Image.UploadChatImage)
	chats.GET("/images/:imageId", image.GetChatImage)

	files := api.Group("/file", auth)
	files.GET("/documents", h.Document.List)
	files.POST("/documents", h.Document.Upload)
	files.GET("/documents/:id/sections/:sectionId/context", h.Document.Context)
	files.GET("/documents/:id", h.Document.Get)
	files.POST("/documents/:id/reindex", h.Document.Reindex)
	files.DELETE("/documents/:id", h.Document.Delete)
	return r
}
