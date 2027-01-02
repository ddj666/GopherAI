package metrics

// Retrieval contains only counts, timing in milliseconds and fixed labels.
// Keep each tool invocation separate so retries do not hide degradation.
type Retrieval struct {
	Mode       string  `json:"rag_mode"`
	Lexical    float64 `json:"rag_lexical_ms"`
	Embedding  float64 `json:"rag_embedding_ms"`
	Vector     float64 `json:"rag_vector_ms"`
	Fusion     float64 `json:"rag_fusion_ms"`
	Supplement float64 `json:"rag_supplement_ms"`
	Rerank     float64 `json:"rag_rerank_ms"`
	Total      float64 `json:"rag_total_ms"`
	Keywords   int     `json:"rag_lexical_candidates"`
	Vectors    int     `json:"rag_vector_candidates"`
	Fused      int     `json:"rag_fusion_candidates"`
	Final      int     `json:"rag_final_candidates"`
	CacheHit   bool    `json:"rag_embedding_cache_hit"`
	Ready      int     `json:"rag_index_ready_count"`
	Pending    int     `json:"rag_index_pending_count"`
	Degraded   bool    `json:"rag_degraded"`
	Reason     string  `json:"rag_degrade_reason"`
}

func (m *Chat) RecordRetrieval(r Retrieval) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retrievals = append(m.retrievals, r)
}
