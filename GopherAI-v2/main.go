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

	if len(os.Args) == 2 && os.Args[1] == "recover-legacy-turns" {
		if err := app.RecoverLegacy(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}
	migrateTitles := len(os.Args) == 2 && os.Args[1] == "migrate-session-titles"
	if err := app.Run(ctx, migrateTitles); err != nil {
		log.Fatal(err)
	}
}
