package metrics

import "time"

type ModelStage int

const (
	ToolDecision ModelStage = iota
	FinalAnswer
	AnswerFallback
	Summary
	ImageDescription
	modelStageCount
)

var stageKeys = [modelStageCount]string{"decision", "final", "fallback", "summary", "image"}

type stageUsage struct {
	calls, missing int
	input, output  int64
}

func (m *Chat) modelGroups() map[string]map[string]any {
	groups := make(map[string]map[string]any)
	for i, u := range m.usage {
		if u.calls == 0 {
			continue
		}
		row := map[string]any{"calls": u.calls, "missing": u.missing, "input_tokens": nil, "output_tokens": nil}
		if u.missing == 0 {
			row["input_tokens"], row["output_tokens"] = u.input, u.output
		}
		groups[stageKeys[i]] = row
	}
	return groups
}

type Usage struct {
	Input, Output, Cached int64
	CacheKnown            bool
}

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
		switch stage {
		case ToolDecision:
			duration := time.Since(started)
			m.times[Decision] += duration
			if m.firstDecision == nil {
				ms := duration.Milliseconds()
				m.firstDecision = &ms
			}
		case FinalAnswer, AnswerFallback:
			m.times[Generation] += time.Since(started)
			if stage == AnswerFallback {
				m.fallbackCount++
			}
		case Summary:
			m.summaryCalls++
			m.summaryModelTime += time.Since(started)
		}
		if usage == nil {
			m.missingUsage++
			group.missing++
		} else {
			group.input += usage.Input
			group.output += usage.Output
			m.input += usage.Input
			m.output += usage.Output
		}
		if usage == nil || !usage.CacheKnown {
			m.missingCache++
			return
		}
		m.hit += usage.Cached
		m.miss += usage.Input - usage.Cached
		m.cacheInput += usage.Input
	}
}
