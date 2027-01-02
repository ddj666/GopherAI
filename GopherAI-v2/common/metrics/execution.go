package metrics

// Fixed keys only. Do not put city names, raw prompts or identifiers in counters.
type Counter int

const (
	HistoryPages Counter = iota
	HistoryComplete
	HistoryHits
	HistoryReads
	WeatherTargets
	WeatherVerified
	WeatherRejected
	WeatherMissing
	BudgetRejected
	EstimateCalls
	EstimateReused
	counterCount
)

var counterNames = [counterCount]string{"history_expand_pages", "history_expand_complete", "history_cache_hits", "history_store_reads", "weather_targets", "weather_verified", "weather_rejected", "weather_missing", "budget_rejections", "estimate_calls", "estimate_reused"}

func (m *Chat) Count(k Counter, delta int) {
	if m == nil || delta == 0 {
		return
	}
	m.mu.Lock()
	m.counters[k] += delta
	m.mu.Unlock()
}

// Completion contains counts and a bounded loop reason, never the original fields.
type Completion struct {
	Reason                       string
	Required, Confirmed, Missing int
}

func (m *Chat) Complete(c Completion) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.completion = c
}
