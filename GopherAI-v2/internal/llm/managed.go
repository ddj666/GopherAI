package llm

import (
	"GopherAI/config"
	"GopherAI/internal/llm/observation"
	"context"
	"errors"
	"net"
	"reflect"
	"slices"
	"sync"
	"time"

	"GopherAI/common/metrics"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type HoldFunc func(context.Context, metrics.ModelStage, []*schema.Message, []*schema.ToolInfo, []model.Option) ([]model.Option, func(*metrics.Usage), func(), error)

// The summary slot belongs to the application, never to an individual request.
func NewManagedProvider(base ModelProvider, h HoldFunc) ManagedProvider {
	p := config.AgentSettings().Model
	return ManagedProvider{Base: base, Hold: h, summary: make(chan struct{}, size(p.SummaryConcurrency, 1)), global: make(chan struct{}, size(p.MaxConcurrency, 6)), image: make(chan struct{}, size(p.ImageConcurrency, 2)), policy: p}
}

type ManagedProvider struct {
	global, image chan struct{}
	policy        config.ModelPolicy
	summary       chan struct{}
	Base          ModelProvider
	Hold          HoldFunc
}

func (p ManagedProvider) NewChatModel(ctx context.Context) (model.ToolCallingChatModel, error) {
	m, err := p.Base.NewChatModel(ctx)
	if err != nil {
		return nil, err
	}
	managed := *Manage(m, p.Hold)
	managed.summary, managed.global, managed.image, managed.policy = p.summary, p.global, p.image, p.policy
	return &managed, nil
}

type stageKey struct{}
type ManagedChatModel struct {
	global, image chan struct{}
	policy        config.ModelPolicy
	summary       chan struct{}
	base          model.ToolCallingChatModel
	tools         []*schema.ToolInfo
	hold          HoldFunc
}

func Manage(m model.ToolCallingChatModel, h HoldFunc) *ManagedChatModel {
	if managed, ok := m.(*ManagedChatModel); ok {
		return managed
	}
	return &ManagedChatModel{base: m, hold: h}
}

var errOptions = errors.New("invalid model options")

func snapshot(tools []*schema.ToolInfo) ([]*schema.ToolInfo, error) {
	p := config.AgentSettings().PrefixCache
	return snapshotTools(tools, p.Enabled && p.StableTools)
}
func snapshotTools(tools []*schema.ToolInfo, stable bool) ([]*schema.ToolInfo, error) {
	out := slices.Clone(tools)
	seen := map[string]bool{}
	for i, t := range tools {
		if t == nil || t.Name == "" || seen[t.Name] {
			return nil, errOptions
		}
		seen[t.Name] = true
		def := *t
		if t.ParamsOneOf != nil {
			params, err := t.ToJSONSchema()
			if err != nil {
				return nil, err
			}
			// EINO builds a new tree for ParameterInfo and OpenAPI inputs.
			// Caller-supplied JSON Schema is returned by reference. Detach that
			// tree, and keep the canonical sorting path for stable prefixes.
			converted := schema.NewParamsOneOfByJSONSchema(params)
			if stable || reflect.DeepEqual(t.ParamsOneOf, converted) {
				converted = schema.NewParamsOneOfByJSONSchema(CopyParameters(params, stable))
			}
			def.ParamsOneOf = converted
		}
		out[i] = &def
	}
	return out, nil
}
func (m *ManagedChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	defs, err := snapshot(tools)
	if err != nil {
		return nil, err
	}
	base, err := m.base.WithTools(defs)
	if err != nil {
		return nil, err
	}
	return &ManagedChatModel{base: base, tools: defs, hold: m.hold, summary: m.summary, global: m.global, image: m.image, policy: m.policy}, nil
}

func (m *ManagedChatModel) begin(ctx context.Context, trace *metrics.Attempt, msgs []*schema.Message, opts []model.Option) ([]model.Option, func(*metrics.Usage), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	stage, ok := ctx.Value(stageKey{}).(metrics.ModelStage)
	if !ok {
		stage = metrics.FinalAnswer
	}
	params := model.GetCommonOptions(&model.Options{}, opts...)
	defs := m.tools
	if params.Tools != nil {
		var err error
		defs, err = snapshot(params.Tools)
		if err != nil {
			return nil, nil, err
		}
		// A per-call selection may narrow the bound registry, never replace a definition.
		if len(m.tools) > 0 {
			for i, def := range defs {
				idx := slices.IndexFunc(m.tools, func(t *schema.ToolInfo) bool { return t.Name == def.Name })
				if idx < 0 {
					return nil, nil, errOptions
				}
				defs[i] = m.tools[idx]
			}
		}
		opts = append(slices.Clone(opts), model.WithTools(defs))
	}
	if params.MaxTokens != nil && *params.MaxTokens <= 0 {
		return nil, nil, errOptions
	}
	if params.ToolChoice != nil {
		switch *params.ToolChoice {
		case schema.ToolChoiceForced:
			if len(defs) == 0 {
				return nil, nil, errOptions
			}
		case schema.ToolChoiceForbidden, schema.ToolChoiceAllowed:
		default:
			return nil, nil, errOptions
		}
	}
	if (stage == metrics.ImageDescription || stage == metrics.Summary) && len(defs) > 0 {
		return nil, nil, errOptions
	}
	start := time.Now()
	release, err := m.acquire(ctx, stage)
	trace.Wait(time.Since(start))
	if err != nil {
		return nil, nil, err
	}
	options, settle, undo, err := m.hold(ctx, stage, msgs, defs, slices.Clone(opts))
	if err != nil {
		release()
		return nil, nil, err
	}
	if err = ctx.Err(); err != nil {
		undo()
		release()
		return nil, nil, err
	}
	observePrefix(ctx, stage, msgs, defs)
	trace.Submit()
	record := metrics.From(ctx).Model(stage)
	var once sync.Once
	finish := func(u *metrics.Usage) {
		once.Do(func() {
			defer release()
			settle(u)
			record(u)
		})
	}
	return options, finish, nil
}
func (m *ManagedChatModel) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	reply, _, err := m.generate(ctx, msgs, opts...)
	return reply, err
}

// GenerateWithUsage returns only the selected attempt's settlement. Earlier
// submissions remain accounted for by the ledger and the attempt trace.
func GenerateWithUsage(ctx context.Context, stage metrics.ModelStage, m *ManagedChatModel, msgs []*schema.Message, opts ...model.Option) (*schema.Message, *metrics.Usage, error) {
	return m.generate(context.WithValue(ctx, stageKey{}, stage), msgs, opts...)
}
func (m *ManagedChatModel) generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, *metrics.Usage, error) {
	var reply *schema.Message
	var settled *metrics.Usage
	err := m.attempt(ctx, func(stage metrics.ModelStage, call, n int) error {
		trace := metrics.From(ctx).StartAttempt(stage, call, n)
		options, finish, e := m.begin(ctx, trace, msgs, opts)
		if e != nil {
			trace.Finish(nil, e, false)
			return e
		}
		attempt, raw := observation.BeginAttempt(ctx, stage, n)
		raw.LogicalCallNo = call
		reply, e = m.base.Generate(attempt, msgs, options...)
		e = providerFailure(ctx, e)
		var sdk observation.SDK
		observeSDK(&sdk, reply)
		u := raw.Settle(sdk)
		settled = u
		finish(u)
		trace.Finish(u, e, true)
		if reply == nil && !raw.RetryAfter.Load() && transient(e) {
			return retryError{e}
		}
		return e
	})
	if err != nil {
		return reply, nil, err
	}
	return reply, settled, nil
}

var ErrModelTimeout = errors.New("model response timeout")

func providerFailure(ctx context.Context, err error) error {
	var n net.Error
	if err != nil && ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || errors.As(err, &n) && n.Timeout()) {
		return errors.Join(ErrModelTimeout, err)
	}
	return err
}
