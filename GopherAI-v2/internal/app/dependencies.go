package app

import (
	"GopherAI/common/chatimage"
	chatapp "GopherAI/internal/application/chat"
	documentapp "GopherAI/internal/application/document"
	historyapp "GopherAI/internal/application/history"
	imageapp "GopherAI/internal/application/image"
	memoryapp "GopherAI/internal/application/memory"
	sessionapp "GopherAI/internal/application/session"
	userapp "GopherAI/internal/application/user"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/integration/mcp"
	"GopherAI/internal/llm"
	"GopherAI/internal/llm/deepseek"
	imagetool "GopherAI/internal/tools/image"
	"GopherAI/internal/transport/httpapi"
	httpchat "GopherAI/internal/transport/httpapi/chat"
	httpdocument "GopherAI/internal/transport/httpapi/document"
	httpimage "GopherAI/internal/transport/httpapi/image"
	httpmemory "GopherAI/internal/transport/httpapi/memory"
	httpsession "GopherAI/internal/transport/httpapi/session"
	httpuser "GopherAI/internal/transport/httpapi/user"
	"GopherAI/model"
	"context"
	"io"
	"log"
	"net/http"

	"gorm.io/gorm"
)

// NewHTTPHandler wires the HTTP app without starting listeners or background maintenance.
func NewHTTPHandler(db *gorm.DB) (http.Handler, func()) {
	// 评测入口只装配 HTTP 层，不启动后台清理任务。
	return newHTTPHandler(db, documentapp.NewService(mysqlstore.NewDocuments(db)), nil)
}

func newHTTPHandler(db *gorm.DB, documents *documentapp.Service, cleanup memoryapp.Notifier) (http.Handler, func()) {
	// 唯一的模型创建入口：聊天、摘要和图片描述都从这里取模型实例。
	models := llm.ProviderFunc(deepseek.NewChatModel)
	store := mysqlstore.NewChatStore(db)
	contextBuilder, summaries := chatapp.NewContextBuilder(mysqlstore.NewPromptStore(db), models)
	weather := mcp.NewWeatherClient()
	images := imageapp.NewService(store, imagetool.NewDescriber(models))
	chatService := chatapp.NewService(store, documents, images, chatapp.NewGenerationManager(), contextBuilder, models, weather.FetchWeather)
	users := userapp.NewService(mysqlstore.NewUserStore(db))
	memories := memoryapp.NewService(mysqlstore.NewMemoryStore(db))
	if cleanup != nil {
		memories.UseCleanup(cleanup)
	}
	handlers := httpapi.Handlers{
		Chat:     httpchat.NewHandler(chatService),
		Session:  httpsession.NewHandler(sessionapp.NewService(store), historyapp.NewService(store)),
		Memory:   httpmemory.NewHandler(memories),
		Document: httpdocument.NewHandler(documents),
		Image: httpimage.NewHandler(func(ctx context.Context, owner string, source io.Reader) (model.ChatImage, error) {
			return chatimage.Save(ctx, db, owner, source)
		}),
		User:       httpuser.NewHandler(users.Login),
		UserExists: users.Exists,
	}
	return httpapi.NewRouter(handlers), func() {
		summaries.Close()
		if err := weather.Close(); err != nil {
			log.Printf("close weather MCP: %v", err)
		}
	}
}

func closeDatabase(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
