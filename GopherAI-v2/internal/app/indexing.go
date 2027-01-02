package app

import (
	"GopherAI/config"
	"GopherAI/internal/application/document"
	"GopherAI/internal/application/indexing"
	store "GopherAI/internal/data/mysql"
	"GopherAI/internal/data/qdrant"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/retrieval"
	"GopherAI/internal/llm/bailian"
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"time"
)

func VectorSpec(c config.RAGConfig) (retrieval.Spec, error) {
	if c.Embedding.Model != bailian.Model || c.Embedding.Provider != "bailian" || c.Embedding.Dimension != bailian.Dimension || c.Qdrant.IndexVersion != bailian.IndexVersion {
		return retrieval.Spec{}, fmt.Errorf("invalid vector index configuration")
	}
	return retrieval.Spec{Version: c.Qdrant.IndexVersion, Model: c.Embedding.Model, Dimension: c.Embedding.Dimension}, nil
}

func startIndexing(ctx context.Context, db *gorm.DB, c config.RAGConfig) (*document.Service, func(), error) {
	if c.Mode != "" && c.Mode != "lexical" && c.Mode != "hybrid" && c.Mode != "hybrid-ranked" {
		return nil, nil, errors.New("invalid rag mode")
	}
	if !c.IndexEnabled && c.Mode != "hybrid" && c.Mode != "hybrid-ranked" {
		return document.NewService(store.NewDocuments(db)), func() {}, nil
	}
	spec, err := VectorSpec(c)
	if err != nil {
		return nil, nil, err
	}
	client, err := bailian.New(c)
	if err != nil {
		return nil, nil, err
	}
	vectors, err := qdrant.New(c.Qdrant)
	if err != nil {
		return nil, nil, err
	}
	index := store.NewVectorStore(db, spec)
	repo := store.NewDocuments(db)
	if c.IndexEnabled {
		repo = store.NewIndexedDocuments(db, spec)
	}
	service := document.NewService(repo)
	if c.Mode == "hybrid" || c.Mode == "hybrid-ranked" {
		service = document.NewHybridService(repo, rag.Retriever{Cache: rag.NewQueryCache(spec), Rerank: c.Mode == "hybrid-ranked", Index: index, Model: client, Vectors: vectors, Limits: c.HybridLexicalLimits()})
	}
	service.SetIndex(index, c.IndexEnabled)
	if !c.IndexEnabled {
		return service, func() { vectors.Close() }, nil
	}
	worker := indexing.Worker{Store: index, Model: client, Vectors: vectors, Spec: spec, BatchSize: c.Embedding.BatchSize, Lease: 120 * time.Second, Permanent: func(err error) bool {
		var api *bailian.HTTPError
		if errors.As(err, &api) {
			return api.Status >= 400 && api.Status < 500 && api.Status != 402 && api.Status != 408 && api.Status != 429
		}
		return errors.Is(err, bailian.ErrInput) || errors.Is(err, bailian.ErrConfig) || errors.Is(err, bailian.ErrResponse)
	}}
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(run) }()
	return service, func() { cancel(); <-done; vectors.Close() }, nil
}
