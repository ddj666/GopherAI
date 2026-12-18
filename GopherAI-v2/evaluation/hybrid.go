package evaluation

import (
	"context"
	"fmt"
	"time"

	"GopherAI/config"
	"GopherAI/internal/data/qdrant"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/retrieval"
	"GopherAI/internal/llm/bailian"
	"github.com/google/uuid"
	sdk "github.com/qdrant/go-client/qdrant"
)

type fixtureIndex struct{}

func (fixtureIndex) Ready(_ context.Context, _ int64, ids []uint) ([]retrieval.Revision, error) {
	var revisions []retrieval.Revision
	for _, id := range ids {
		revisions = append(revisions, retrieval.Revision{DocumentID: id, Generation: 1})
	}
	return revisions, nil
}

func RunRetrieval(split, mode string) (report RAGReport, err error) {
	if mode == "lexical" {
		return RunHybridBaseline(split)
	}
	if (mode != "vector" && mode != "hybrid" && mode != "hybrid-ranked") || (split != "dev" && split != "test" && split != "all") {
		return report, fmt.Errorf("invalid retrieval experiment")
	}
	if err = config.InitConfig(); err != nil {
		return report, err
	}
	c := config.GetConfig().RAG
	client, err := bailian.New(c)
	if err != nil {
		return report, err
	}
	c.Qdrant.Collection = "gopherai_eval_" + uuid.NewString()
	v, err := qdrant.New(c.Qdrant)
	if err != nil {
		return report, err
	}
	defer v.Close()
	admin, err := sdk.NewClient(&sdk.Config{Host: c.Qdrant.Host, Port: c.Qdrant.GRPCPort, SkipCompatibilityCheck: true})
	if err != nil {
		return report, err
	}
	defer admin.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = v.EnsureCollection(ctx); err != nil {
		return report, err
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if e := admin.DeleteCollection(cleanup, c.Qdrant.Collection); e != nil && err == nil {
			err = e
		}
	}()
	r := rag.Retriever{Cache: rag.NewQueryCache(retrieval.Spec{Model: c.Embedding.Model, Version: c.Qdrant.IndexVersion, Dimension: c.Embedding.Dimension}), Rerank: mode == "hybrid-ranked", Model: client, Index: fixtureIndex{}, Vectors: v, VectorOnly: mode == "vector", Strict: true, Limits: c.HybridLexicalLimits()}
	report, err = runRAG(true, split, &experiment{r, client, v})
	report.Retriever = mode
	return
}

type experiment struct {
	retriever rag.Retriever
	client    *bailian.Client
	vectors   *qdrant.Client
}

func (e *experiment) prepare(docs map[string]rag.Snapshot) error {
	ctx := context.Background()
	var n uint
	for _, doc := range docs {
		texts := make([]string, len(doc.Sections))
		for i, s := range doc.Sections {
			n++
			doc.Sections[i].ID = n
			doc.Sections[i].DocumentID = doc.Document.ID
			texts[i] = retrieval.Input(doc.Document.FileName, s.Heading, s.Text)
		}
		embeddings, err := e.client.EmbedDocuments(ctx, texts)
		if err != nil {
			return err
		}
		points := make([]retrieval.Point, len(texts))
		for i, s := range doc.Sections {
			points[i] = retrieval.Point{Section: retrieval.Section{ID: s.ID, Position: s.Position, ContentHash: retrieval.Hash(texts[i])}, Vector: embeddings[i]}
		}
		if err = e.vectors.Upsert(ctx, 1, retrieval.Revision{DocumentID: doc.Document.ID, Generation: 1}, points); err != nil {
			return err
		}
	}
	return nil
}

// Count relevant vector-only candidates before truncation, distinct from
// relevant evidence that survived both fusion and final selection.
func measureRecall(x rag.Recall, docs []rag.Snapshot, labels map[sectionIdentity]ragLabel, hybrid bool) *routeStats {
	relevant := map[uint]string{}
	for _, d := range docs {
		for _, s := range d.Sections {
			l := labels[sectionIdentity{d.Document.FileName, s.Heading}]
			if l.Relevance >= relevantGrade {
				relevant[s.ID] = l.EvidenceKey
			}
		}
	}
	keys := func(hits []retrieval.Candidate) map[string]bool {
		seen := map[string]bool{}
		for _, h := range hits {
			if k := relevant[h.ID]; k != "" {
				seen[k] = true
			}
		}
		return seen
	}
	lex, vec, ranked := keys(x.Lexical), keys(x.Vector), keys(x.Ranked)
	stats := &routeStats{Keyword: len(lex), Vector: len(vec), Fused: len(ranked)}
	if hybrid {
		for k := range vec {
			if !lex[k] {
				stats.Unique++
			}
		}
	}
	return stats
}

type recallSummary struct {
	Lexical float64 `json:"lexicalRecall20,omitempty"`
	Vector  float64 `json:"vectorRecall20"`
	Ranked  float64 `json:"rankedRecall12"`
	Unique  int     `json:"vectorOnlyEvidence"`
}
type routeStats struct {
	Calibration []sample `json:"calibration,omitempty"`
	Keyword     int      `json:"lexicalHits20"`
	Vector      int      `json:"vectorHits20"`
	Unique      int      `json:"vectorOnlyHits20"`
	Fused       int      `json:"rankedHits12"`
}

type sample struct {
	Score    float32
	Relevant bool
	Lexical  int
}

func (dev *routeStats) calibrate(x rag.Recall, docs []rag.Snapshot, labels map[sectionIdentity]ragLabel) {
	lex := map[uint]int{}
	for _, h := range x.Lexical {
		lex[h.ID] = h.LexicalScore
	}
	grades := map[uint]int{}
	for _, d := range docs {
		for _, s := range d.Sections {
			grades[s.ID] = labels[sectionIdentity{d.Document.FileName, s.Heading}].Relevance
		}
	}
	for _, h := range x.Vector {
		dev.Calibration = append(dev.Calibration, sample{h.VectorScore, grades[h.ID] >= relevantGrade, lex[h.ID]})
	}
}
