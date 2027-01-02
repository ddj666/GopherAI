package chat

import (
	"GopherAI/internal/domain/chat"
	"context"
	"errors"
	"github.com/google/uuid"
	"slices"
	"strings"
	"sync"
)

var ErrStopped = errors.New("generation stopped")

type Execution struct {
	Owner       string
	RequestID   string
	ExecutionID string
}

type GenerationManager struct {
	worker string
	runs   sync.Map
}

func NewGenerationManager() *GenerationManager { return &GenerationManager{worker: uuid.NewString()} }

func (m *GenerationManager) Register(ctx context.Context, key Execution) (*Generation, bool) {
	ctx, cancel := context.WithCancel(ctx)
	run := &Generation{ctx: ctx, cancel: cancel, done: make(chan struct{}), key: key}
	if _, exists := m.runs.LoadOrStore(key, run); exists {
		cancel()
		return nil, false
	}
	return run, true
}

func (m *GenerationManager) Get(key Execution) (*Generation, bool) {
	value, found := m.runs.Load(key)
	if !found {
		return nil, false
	}
	return value.(*Generation), true
}

func (m *GenerationManager) Stop(ctx context.Context, key Execution) error {
	run, found := m.Get(key)
	if !found {
		return nil
	}
	run.stop()
	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *GenerationManager) Release(run *Generation) {
	if m.runs.CompareAndDelete(run.key, run) {
		run.cancel()
		close(run.done)
	}
}

type Outcome struct {
	Code    string
	Status  chat.TurnStatus
	Content string
	Message string
	Steps   []chat.ToolStep
}

type Generation struct {
	plan         *chat.Plan
	key          Execution
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}
	mu           sync.Mutex
	stopped      bool
	leaseLost    bool
	finalized    bool
	text         strings.Builder
	progress     chat.Progress
	active       []activeTool
	revision     uint64
	stepSequence int
	steps        []chat.ToolStep
}

func (g *Generation) Context() context.Context { return g.ctx }

func (g *Generation) Append(text string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return ErrStopped
	}
	g.text.WriteString(text)
	return nil
}

func (g *Generation) stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.finalized && !g.stopped {
		g.revision++
		g.stopped = true
		g.cancel()
	}
}

func (g *Generation) loseLease() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.finalized {
		g.leaseLost = true
		g.cancel()
	}
}

// Finish serializes stop with each persistence attempt.
func (g *Generation) Finish(outcome Outcome, save func(Outcome) error) (Outcome, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.finalized || g.leaseLost {
		return outcome, chat.ErrTurnConflict
	}
	outcome.Steps = slices.Clone(g.steps)
	if g.stopped {
		for _, pending := range g.active {
			outcome.Steps = append(outcome.Steps, chat.ToolStep{StepID: pending.StepID, Name: pending.Type, Input: pending.input, Status: "stopped", Output: "已停止"})
		}
		outcome.Status = chat.Stopped
		outcome.Content = g.text.String()
		outcome.Message = ""
		outcome.Code = ""
	}
	err := save(outcome)
	g.finalized = err == nil

	return outcome, err
}

func (g *Generation) Plan() *chat.Plan { g.mu.Lock(); defer g.mu.Unlock(); return g.plan.Copy() }
func (g *Generation) UpdatePlan(p *chat.Plan) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized || g.key.ExecutionID != p.ExecutionID {
		return ErrStopped
	}
	if g.plan == nil || p.Sequence > g.plan.Sequence {
		g.plan = p.Copy()
		g.revision++
	}
	return nil
}
