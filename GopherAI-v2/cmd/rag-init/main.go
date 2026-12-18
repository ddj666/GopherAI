package main

import (
	"GopherAI/config"
	"GopherAI/internal/data/qdrant"
	"context"
	"fmt"
	"log"
	"time"
)

func run() error {
	cfg := config.GetConfig().RAG.Qdrant
	c, err := qdrant.New(cfg)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = c.EnsureCollection(ctx); err != nil {
		return err
	}
	fmt.Println("Qdrant ready:", cfg.Collection)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
