package metrics

import (
	"encoding/json"
	"log"
	"strings"
	"time"
)

const executionLimit = 16000

type ModelGroup struct {
	Stage   string `json:"stage"`
	Calls   int    `json:"calls"`
	Elapsed int64  `json:"elapsedMs"`
	Input   *int64 `json:"inputTokens,omitempty"`
	Output  *int64 `json:"outputTokens,omitempty"`
}
type ToolTiming struct {
	Outcome  string `json:"outcome,omitempty"`
	State    string `json:"state"`
	StepID   string `json:"stepId"`
	Attempt  int    `json:"attempt"`
	Duration int64  `json:"durationMs"`
	Start    int64  `json:"startMs"`
	Reused   int    `json:"reused,omitempty"`
}
type Timing struct {
	Elapsed      int64  `json:"elapsedMs"`
	Candidate    *int64 `json:"firstCandidateMs"`
	Verified     *int64 `json:"firstVerifiedMs"`
	Written      *int64 `json:"firstWrittenMs"`
	Review       int64  `json:"reviewMs"`
	Verification int64  `json:"verificationMs"`
	BufferWait   int64  `json:"bufferWaitMs"`
}

// Details is also the public whitelist. Do not include prompts, error
// messages, source text, arguments, reasoning or raw provider responses.
type Details struct {
	Version     int          `json:"schemaVersion"`
	ID          string       `json:"executionId"`
	Logical     int          `json:"logicalCalls"`
	Calls       int          `json:"modelCalls"`
	Retries     int          `json:"modelRetries"`
	Attempts    int          `json:"gatewayAttempts"`
	Missing     int          `json:"missingUsage"`
	Reviews     int          `json:"reviewCalls"`
	Fallbacks   int          `json:"fallbackCalls"`
	Tools       int          `json:"toolCalls"`
	ToolRetries int          `json:"toolRetries"`
	Reused      int          `json:"reused"`
	Completed   int          `json:"completedTasks"`
	Replans     int          `json:"replans"`
	Rounds      int          `json:"rounds"`
	Queue       int64        `json:"queueMs"`
	First       *int64       `json:"firstTextMs"`
	Input       *int64       `json:"inputTokens,omitempty"`
	Output      *int64       `json:"outputTokens,omitempty"`
	Hit         *int64       `json:"cacheHitTokens,omitempty"`
	Miss        *int64       `json:"cacheMissTokens,omitempty"`
	Cost        *Estimate    `json:"cost,omitempty"`
	Timing      *Timing      `json:"timing,omitempty"`
	Groups      []ModelGroup `json:"groups,omitempty"`
	Steps       []ToolTiming `json:"toolTimings,omitempty"`
	Truncated   bool         `json:"truncated"`
}
type snapshot struct {
	Details
	Status       string `json:"status"`
	Reason       string `json:"reason"`
	Compressions int    `json:"compressions"`
	Trimmed      int    `json:"trimmedTokens"`
	ToolLogical  int    `json:"toolLogicalCalls"`
}

func (m *Chat) Execution(id, status, reason string, completed, replans int) *string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cost := estimate(m.modelDetails)
	// A partly populated observer must never manufacture a zero charge.
	if len(m.modelDetails) < m.modelCalls {
		cost = Estimate{Unpriced: m.modelCalls}
	}
	d := Details{Version: 2, ID: id, Logical: m.logical, Calls: m.modelCalls, Retries: m.retries, Attempts: len(m.modelDetails), Missing: m.missingUsage,
		Reviews: m.usage[AnswerReview].calls, Fallbacks: m.fallbackCount, Tools: m.toolCalls, ToolRetries: m.toolRetries, Reused: m.reused, Completed: completed, Replans: replans,
		Rounds: m.decisionRounds, Queue: m.queue.Milliseconds(), First: m.firstText, Cost: &cost, Steps: m.toolSamples,
		Timing: &Timing{time.Since(m.started).Milliseconds(), m.firstCandidate, m.firstVerified, m.firstText, m.usage[AnswerReview].elapsed.Milliseconds(), m.verification.Milliseconds(), m.bufferWait.Milliseconds()}}
	if !m.unknownInput {
		d.Input = &m.input
	}
	if !m.unknownOutput {
		d.Output = &m.output
	}
	if !m.unknownInput && m.modelCalls > 0 && m.cache.known == m.modelCalls {
		d.Hit = &m.cache.hit
		miss := m.input - m.cache.hit
		d.Miss = &miss
	}
	for i := range m.usage {
		g := &m.usage[i]
		if g.calls == 0 {
			continue
		}
		row := ModelGroup{Stage: stageKeys[i], Calls: g.calls, Elapsed: g.elapsed.Milliseconds()}
		if !g.unknownInput {
			row.Input = &g.input
		}
		if !g.unknownOutput {
			row.Output = &g.output
		}
		d.Groups = append(d.Groups, row)
	}
	s := snapshot{d, status, reason, m.compressions, m.trimmedTokens, m.toolCalls - m.toolRetries}
	for level := 0; level < 3; level++ {
		// Encode into the returned string's backing storage. Only the
		// encoder's trailing newline is outside the stored JSON limit.
		var buf strings.Builder
		if err := json.NewEncoder(&buf).Encode(&s); err != nil {
			break
		}
		v := strings.TrimSuffix(buf.String(), "\n")
		if len(v) <= executionLimit {
			return &v
		}
		s.Truncated = true
		if level == 0 {
			s.Steps = nil
		} else {
			s.Groups = nil
			s.Reason = ""
		}
	}
	log.Print("chat execution summary unavailable")
	return nil
}

func ReadDetails(raw *string, id string) *Details {
	if raw == nil || len(*raw) > executionLimit {
		return nil
	}
	var d Details
	if json.Unmarshal([]byte(*raw), &d) != nil || d.ID != id || d.Version < 1 || d.Version > 2 {
		return nil
	}
	if d.Version == 1 {
		d.Cost = nil
		d.Timing = nil
		d.Groups = nil
		d.Steps = nil
	}
	if d.Version == 2 && (d.Timing == nil || d.Cost == nil) {
		return nil
	}
	return &d
}

// All marks share the HTTP request start. A missing mark is not zero.
func (m *Chat) Candidate() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.firstCandidate == nil {
		n := time.Since(m.started).Milliseconds()
		m.firstCandidate = &n
	}
}
func (m *Chat) Verified() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.firstVerified == nil {
		n := time.Since(m.started).Milliseconds()
		m.firstVerified = &n
	}
}
func (m *Chat) Checked(work, buffer time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verification += work
	m.bufferWait += buffer
}

// Parallel attempts have individual start offsets. Wall time never sums them.
func (m *Chat) ToolElapsed(id string, attempt int, start time.Time, d time.Duration, state, outcome string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch state {
	case "ok", "timeout", "stopped", "canceled":
	default:
		state = "failed"
	}
	if !(state == "ok" && outcome == "empty" || state == "failed" && outcome == "unavailable") {
		outcome = ""
	}
	m.toolSamples = append(m.toolSamples, ToolTiming{Outcome: outcome, State: state, StepID: id, Attempt: attempt, Duration: d.Milliseconds(), Start: start.Sub(m.started).Milliseconds()})
}
func (m *Chat) Reuse(id string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reused++
	for i := len(m.toolSamples) - 1; i >= 0; i-- {
		if id != "" && m.toolSamples[i].StepID == id {
			m.toolSamples[i].Reused++
			return
		}
	}
}
