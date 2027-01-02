package rag

import (
	"GopherAI/common/metrics"
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"GopherAI/internal/domain/retrieval"
)

type Revisions interface {
	Ready(context.Context, int64, []uint) ([]retrieval.Revision, error)
}
type Embedder interface {
	EmbedQuery(context.Context, string) ([]float32, error)
}
type VectorSearch interface {
	Search(context.Context, int64, []retrieval.Revision, []float32, uint64) ([]retrieval.Candidate, error)
}
type Retriever struct {
	Cache              *QueryCache
	Index              Revisions
	Model              Embedder
	Vectors            VectorSearch
	Limits             retrieval.LexicalLimits
	VectorOnly, Strict bool
	Rerank             bool
}
type Recall struct {
	Timing                  metrics.Retrieval
	Lexical, Vector, Ranked []retrieval.Candidate
	Matches                 []Match
	Filtered                bool
}

func fuse(lex, vec []retrieval.Candidate) []retrieval.Candidate {
	type key struct {
		doc uint
		pos int
	}
	seen := map[key]int{}
	var out []retrieval.Candidate
	for route, list := range [][]retrieval.Candidate{lex, vec} {
		for _, c := range list[:min(20, len(list))] {
			k := key{c.DocumentID, c.Position}
			i, ok := seen[k]
			if !ok {
				i = len(out)
				seen[k] = i
				out = append(out, retrieval.Candidate{Revision: c.Revision, Section: c.Section})
			}
			h := &out[i]
			if route == 0 && h.LexicalRank == 0 && c.LexicalRank > 0 {
				h.LexicalRank, h.LexicalScore = c.LexicalRank, c.LexicalScore
				h.RRFScore += 1 / (60 + float64(c.LexicalRank))
			} else if route == 1 && h.VectorRank == 0 && c.VectorRank > 0 {
				h.Section, h.Revision = c.Section, c.Revision
				h.VectorRank, h.VectorScore = c.VectorRank, c.VectorScore
				h.RRFScore += 1 / (60 + float64(c.VectorRank))
			}
		}
	}
	slices.SortStableFunc(out, func(a, b retrieval.Candidate) int { return cmp.Compare(b.RRFScore, a.RRFScore) })
	return out
}

func elapsed(start time.Time) float64 { return float64(time.Since(start)) / float64(time.Millisecond) }

func (r Retriever) Retrieve(ctx context.Context, owner int64, docs []Snapshot, q string, strategy Strategy) (result Recall, err error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	m := metrics.Retrieval{Mode: "hybrid"}
	if r.VectorOnly {
		m.Mode = "vector"
	} else if r.Rerank {
		m.Mode = "hybrid-ranked"
	}
	if r.Index == nil && r.Model == nil && r.Vectors == nil {
		m.Mode = "lexical"
		hits := recallLexical(ctx, docs, q, retrieval.LexicalLimits{PerFile: 3})
		m.Lexical = elapsed(start)
		m.Keywords = len(hits)
		result.Matches = SelectEvidence(docs, hits, strategy)
	} else {
		result, err = r.retrieve(ctx, owner, docs, q, strategy, &m)
	}
	if ctx.Err() != nil {
		result = Recall{}
		err = ctx.Err()
	}
	m.Final = len(result.Matches)
	m.Total = elapsed(start)
	m.Degraded = m.Reason != ""
	result.Timing = m
	metrics.From(ctx).RecordRetrieval(m)
	return
}

func (r Retriever) retrieve(ctx context.Context, owner int64, docs []Snapshot, q string, strategy Strategy, m *metrics.Retrieval) (Recall, error) {
	var result Recall
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if r.Index == nil || r.Model == nil || r.Vectors == nil {
		return result, errors.New("incomplete retrieval configuration")
	}
	ids := make([]uint, len(docs))
	byID := map[uint]Snapshot{}
	for i, d := range docs {
		if d.Document.ID == 0 || (d.Document.UserID != 0 && d.Document.UserID != owner) {
			return result, errors.New("invalid document scope")
		}
		ids[i] = d.Document.ID
		byID[ids[i]] = d
	}
	if len(ids) == 0 {
		return result, nil
	}
	revs, err := r.Index.Ready(ctx, owner, ids)
	if err != nil {
		return result, err
	}
	allowed := map[retrieval.Revision]bool{}
	for _, rev := range revs {
		if _, ok := byID[rev.DocumentID]; !ok || rev.Generation <= 0 {
			return result, errors.New("invalid revision scope")
		}
		allowed[rev] = true
	}
	m.Ready = len(allowed)
	m.Pending = len(ids) - m.Ready
	var backup *lexicalFallback
	fallback := func(reason string) (Recall, error) {
		if err := ctx.Err(); err != nil {
			return Recall{}, err
		}
		m.Reason = reason
		started := time.Now()
		var hits []retrieval.Candidate
		if backup != nil {
			hits = orderedCandidates(backup.hits, backup.terms, 0)
		} else {
			hits = recallLexical(ctx, docs, q, retrieval.LexicalLimits{PerFile: 3})
		}
		m.Lexical += elapsed(started)
		m.Keywords = len(hits)
		kept := hits
		if r.Rerank {
			started = time.Now()
			kept = rankEvidence(q, byID, hits, strategy, false)
			m.Rerank = elapsed(started)
		}
		return Recall{Matches: SelectEvidence(docs, kept, strategy), Filtered: len(hits) > 0 && len(kept) == 0}, nil
	}
	if (r.Strict || r.VectorOnly) && len(allowed) != len(ids) {
		return result, errors.New("incomplete evaluation index")
	}
	if len(revs) == 0 {
		return fallback("no_ready_index")
	}
	// Reserve the last 100 ms for local evidence selection or lexical fallback.
	deadline, _ := ctx.Deadline()
	remote, stop := context.WithDeadline(ctx, deadline.Add(-100*time.Millisecond))
	defer stop()
	type response struct {
		vector            []float32
		hits              []retrieval.Candidate
		err               error
		hit               bool
		embedding, search float64
	}
	ch := make(chan response, 1)
	go func() {
		var resp response
		start := time.Now()
		resp.vector, resp.hit, resp.err = r.Cache.embed(remote, r.Model, owner, q)
		resp.embedding = elapsed(start)
		if resp.err == nil {
			bounded, cancel := context.WithTimeout(remote, 150*time.Millisecond)
			defer cancel()
			start = time.Now()
			resp.hits, resp.err = r.Vectors.Search(bounded, owner, revs, resp.vector, 20)
			resp.search = elapsed(start)
		}
		ch <- resp
	}()
	if !r.VectorOnly {
		limits := r.Limits
		if limits.TopK > 20 || limits.TopK == 0 {
			limits.TopK = 20
		}
		started := time.Now()
		if !r.Strict && limits.PerFile >= 3 {
			backup = &lexicalFallback{}
		}
		result.Lexical = scanLexical(ctx, docs, q, limits, backup)
		m.Lexical = elapsed(started)
		m.Keywords = len(result.Lexical)
	}
	var resp response
	select {
	case <-ctx.Done():
		return Recall{}, ctx.Err()
	case <-remote.Done():
		if r.Strict || r.VectorOnly {
			return Recall{}, remote.Err()
		}
		return fallback("remote_timeout")
	case resp = <-ch:
		m.CacheHit, m.Embedding, m.Vector = resp.hit, resp.embedding, resp.search
	}
	if err := ctx.Err(); err != nil {
		return Recall{}, err
	}
	if resp.err != nil || len(resp.hits) == 0 {
		if r.Strict || r.VectorOnly {
			if resp.err != nil {
				return Recall{}, resp.err
			}
			return Recall{}, errors.New("empty vector response")
		}
		if resp.vector == nil {
			return fallback("embedding_unavailable")
		}
		return fallback("vector_unavailable")
	}
	for _, h := range resp.hits {
		if !allowed[h.Revision] || h.VectorRank <= 0 {
			continue
		}
		if _, ok := resolve(byID[h.DocumentID], h); ok {
			result.Vector = append(result.Vector, h)
		}
	}
	if (r.Strict || r.VectorOnly) && len(result.Vector) != len(resp.hits) {
		return Recall{}, errors.New("invalid vector evidence")
	}
	if len(result.Vector) == 0 {
		return fallback("invalid_points")
	}
	m.Vectors = len(result.Vector)
	started := time.Now()
	seen := map[passageKey]bool{}
	for _, h := range fuse(result.Lexical, result.Vector) {
		s, ok := resolve(byID[h.DocumentID], h)
		if !ok {
			continue
		}
		if !r.Rerank {
			key := strategy.fingerprint(h.DocumentID, s)
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		result.Ranked = append(result.Ranked, h)
		if len(result.Ranked) == 12 {
			break
		}
	}
	m.Fusion = elapsed(started)
	m.Fused = len(result.Ranked)
	pool := result.Ranked
	if r.Rerank {
		scored := slices.Clone(pool)
		started = time.Now()
		err := r.supplement(remote, owner, revs, resp.vector, scored, byID)
		m.Supplement = elapsed(started)
		if ctx.Err() != nil {
			return Recall{}, ctx.Err()
		}
		if err != nil {
			if r.Strict {
				return Recall{}, err
			}
			m.Reason = "supplement_unavailable"
			scored = pool
		}
		started = time.Now()
		pool = rankEvidence(q, byID, scored, strategy, err == nil)
		m.Rerank = elapsed(started)
		result.Filtered = len(pool) == 0
	}
	result.Matches = SelectEvidence(docs, pool, strategy)
	return result, nil
}
