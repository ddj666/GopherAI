package metrics

import (
	"math"
	"time"
)

type ModelStage int

const (
	ToolDecision ModelStage = iota
	FinalAnswer
	AnswerFallback
	Summary
	ImageDescription
	AnswerReview
	modelStageCount
)

var stageKeys = [modelStageCount]string{"decision", "final", "fallback", "summary", "image", "review"}

type stageUsage struct {
	unknownInput, unknownOutput bool
	cache                       cacheTotals
	elapsed                     time.Duration
	calls, missing              int
	input, output               int64
}

func (m *Chat) modelGroups() map[string]map[string]any {
	groups := make(map[string]map[string]any)
	for i, u := range m.usage {
		if u.calls == 0 {
			continue
		}
		row := map[string]any{"calls": u.calls, "missing": u.missing, "input_tokens": nil, "output_tokens": nil}
		if !u.unknownInput {
			row["input_tokens"] = u.input
		}
		if !u.unknownOutput {
			row["output_tokens"] = u.output
		}
		u.cache.fields(row, u.calls, u.input)
		row["model_ms"] = u.elapsed.Milliseconds()
		groups[stageKeys[i]] = row
	}
	return groups
}

type Usage struct {
	Input, Output, Cached    int64
	InputKnown, OutputKnown  bool
	CacheKnown, CacheInvalid bool
	pricing                  pricingCache
}

type pricingCache struct {
	hit   int64
	known bool
}

// SetPricingCache records a wire-confirmed counter without enabling
// cache observation. It never affects budget admission or public usage.
func (u *Usage) SetPricingCache(hit int64) {
	u.pricing = pricingCache{hit: hit, known: true}
}

// SDK counters are integers. A positive count is unambiguous. Zero
// requires explicit presence on the wire. Conflicts clear both fields
// of the affected counter (value and presence).
func (u *Usage) HasInput() bool  { return u != nil && (u.Input > 0 || u.Input == 0 && u.InputKnown) }
func (u *Usage) HasOutput() bool { return u != nil && (u.Output > 0 || u.Output == 0 && u.OutputKnown) }

func (m *Chat) Model(stage ModelStage) func(*Usage) {
	if m == nil {
		return func(*Usage) {}
	}
	started := time.Now()
	return func(usage *Usage) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.modelCalls++
		group := &m.usage[stage]
		group.calls++
		group.elapsed += time.Since(started)
		group.cache.add(usage)
		m.cache.add(usage)
		switch stage {
		case ToolDecision:
			duration := time.Since(started)
			m.times[Decision] += duration
			if m.firstDecision == nil {
				ms := duration.Milliseconds()
				m.firstDecision = &ms
			}
		case FinalAnswer, AnswerFallback, AnswerReview:
			m.times[Generation] += time.Since(started)
			if stage == AnswerFallback {
				m.fallbackCount++
			}
		case Summary:
			m.summaryCalls++
			m.summaryModelTime += time.Since(started)
		}
		if !usage.HasInput() || !usage.HasOutput() {
			m.missingUsage++
			group.missing++
		}
		if usage.HasInput() {
			addCount(&group.input, &group.unknownInput, usage.Input)
			addCount(&m.input, &m.unknownInput, usage.Input)
		} else {
			group.unknownInput = true
			m.unknownInput = true
		}
		if usage.HasOutput() {
			addCount(&group.output, &group.unknownOutput, usage.Output)
			addCount(&m.output, &m.unknownOutput, usage.Output)
		} else {
			group.unknownOutput = true
			m.unknownOutput = true
		}
		if !usage.HasInput() || !usage.CacheKnown || usage.CacheInvalid || usage.Cached < 0 || usage.Cached > usage.Input {
			m.missingCache++
			return
		}
	}
}

func addCount(total *int64, unknown *bool, n int64) {
	if n > math.MaxInt64-*total {
		*unknown = true
		return
	}
	*total += n
}
