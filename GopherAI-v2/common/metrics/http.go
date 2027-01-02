package metrics

// HTTPAttempt contains only timings and fixed categories. A nil duration
// indicates an unobserved phase, distinct from a sub-millisecond phase.
type HTTPAttempt struct {
	LogicalCallNo int    `json:"logical_call_no,omitempty"`
	Stage         string `json:"stage"`
	Attempt       int    `json:"attempt"`
	State         string `json:"state"`
	Status        int    `json:"status,omitempty"`
	Reused        *bool  `json:"connection_reused,omitempty"`
	Wait          *int64 `json:"get_conn_ms,omitempty"`
	DNS           *int64 `json:"dns_ms,omitempty"`
	Connect       *int64 `json:"connect_ms,omitempty"`
	TLS           *int64 `json:"tls_ms,omitempty"`
	TTFB          *int64 `json:"upstream_ttfb_ms,omitempty"`
	Read          *int64 `json:"response_read_ms,omitempty"`
}

// ObserveHTTP records in submission order. The snapshot must never call
// back into Chat. It may still be pending at cancellation.
func (m *Chat) ObserveHTTP(stage ModelStage, n int, snapshot func() HTTPAttempt) {
	if m == nil || stage < 0 || stage >= modelStageCount || snapshot == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.httpAttempts = append(m.httpAttempts, func() HTTPAttempt {
		row := snapshot()
		row.Stage, row.Attempt = stageKeys[stage], n
		return row
	})
}
