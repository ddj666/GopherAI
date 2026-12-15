package main

import (
	"GopherAI/internal/app"
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	migrateTitles := len(os.Args) == 2 && os.Args[1] == "migrate-session-titles"
	if err := app.Run(ctx, migrateTitles); err != nil {
		log.Fatal(err)
	}
}
