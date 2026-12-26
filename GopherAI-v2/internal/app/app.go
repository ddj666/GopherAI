package app

import (
	"GopherAI/common/chatimage"
	"GopherAI/common/mysql"
	"GopherAI/common/rabbitmq"
	"GopherAI/config"
	"GopherAI/internal/application/externalmessage"

	memoryapp "GopherAI/internal/application/memory"
	sessionapp "GopherAI/internal/application/session"
	mysqlstore "GopherAI/internal/data/mysql"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
)

func Run(ctx context.Context, migrateTitles bool) (err error) {
	if err := config.InitConfig(); err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if migrateTitles {
		db, openErr := mysql.Open()
		if openErr != nil {
			return fmt.Errorf("init mysql: %w", openErr)
		}
		defer func() { err = errors.Join(err, closeDatabase(db)) }()
		if err := mysqlstore.MigrateDerivedTitles(ctx, db, sessionapp.DeriveTitle); err != nil {
			return fmt.Errorf("migrate session titles: %w", err)
		}
		return nil
	}

	db, initErr := mysql.OpenMigrated()
	if db != nil {
		defer func() { err = errors.Join(err, closeDatabase(db)) }()
	}
	if initErr != nil {
		return fmt.Errorf("init mysql: %w", initErr)
	}
	documents, stopIndex, err := startIndexing(ctx, db, config.GetConfig().RAG)
	if err != nil {
		return err
	}
	defer stopIndex()
	stopRecovery := startRecovery(ctx, mysqlstore.NewChatStore(db), documents)
	defer stopRecovery()
	if ctx.Err() != nil {
		return nil
	}

	// 历史快照清理在后台分批执行：服务启动后继续处理上次未完成的任务，
	// 用户删除记忆时只创建任务并立即返回。
	cleanupCtx, cancelCleanup := context.WithCancel(ctx)
	cleanupDone := make(chan struct{})
	cleanupWorker := memoryapp.NewCleanupWorker(mysqlstore.NewMemoryStore(db))
	go func() {
		defer close(cleanupDone)
		cleanupWorker.Run(cleanupCtx)
	}()
	defer func() {
		cancelCleanup()
		<-cleanupDone
	}()

	conf := config.GetConfig()
	closeQueue, err := rabbitmq.Start(conf.Rabbitmq, externalmessage.New(mysqlstore.NewChatStore(db), func(owner, id string) error {
		f, _, e := chatimage.Open(owner, id)
		if e != nil {
			return e
		}
		return f.Close()
	}))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeQueue()) }()
	handler, closeHandler := newHTTPHandler(db, documents, cleanupWorker)
	defer closeHandler()

	imageCtx, cancelImages := context.WithCancel(ctx)
	imagesDone := make(chan struct{})
	go func() {
		defer close(imagesDone)
		chatimage.ReapExpired(imageCtx, db)
	}()
	defer func() {
		cancelImages()
		<-imagesDone
	}()

	addr := net.JoinHostPort(conf.MainConfig.Host, strconv.Itoa(conf.MainConfig.Port))
	return serve(ctx, &http.Server{Addr: addr, Handler: handler})
}
