package executor

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/tool"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

type Request struct {
	Control             *tool.Result
	ID, Name, Arguments string
	Tasks               []string
	Reject              string
}
type Item struct {
	Request
	Entry             tool.Entry
	Call              tool.Call
	Result            tool.Result
	Cached, Exhausted bool
	shared            int
}
type key struct {
	Name string
	Args tool.ArgumentsKey
}
type Executor struct {
	rejected                                              map[key]bool
	Retry                                                 func([]string) error
	cache                                                 map[key]tool.Result
	Used, History, Max, MaxHistory, PerRound, MaxAttempts int
	attempts                                              atomic.Int32
	Options                                               config.AgentConfig
	Notify                                                func(string, string, string) error
}

func fallback(n, d int) int {
	if n < 1 {
		return d
	}
	return n
}
func New(c config.AgentConfig) *Executor {
	return &Executor{rejected: make(map[key]bool), Options: c, cache: make(map[key]tool.Result), Max: fallback(c.MaxExecutions, 3), MaxHistory: fallback(c.MaxHistoryExecutions, 3), PerRound: fallback(c.MaxCallsPerRound, 4), MaxAttempts: fallback(c.Executor.MaxNormalAttempts, 12)}
}
func (e *Executor) Attempts() int { return int(e.attempts.Load()) }
func (e *Executor) Allowed(history bool) bool {
	if history {
		return e.History < e.MaxHistory
	}
	return e.Used < e.Max
}
func (e *Executor) prepare(reg tool.Registry, reqs []Request) []Item {
	rows := make([]Item, len(reqs))
	unique := map[key]int{}
	for i, r := range reqs {
		v := &rows[i]
		v.Request = r
		v.shared = -1
		entry, ok := reg.Lookup(r.Name)
		v.Entry = entry
		switch {
		case r.Control != nil:
			v.Result = *r.Control
		case r.Reject != "":
			v.Result = tool.Result{Status: "blocked", Message: r.Reject}
		case !ok:
			v.Result = tool.Result{Status: "invalid", Message: "本轮没有这个工具。"}
		case i >= e.PerRound:
			v.Result = tool.Result{Status: "limit", Message: "本轮调用次数达到上限。"}
		case entry.Unavailable != "":
			v.Result = tool.Result{Status: "unavailable", Message: entry.Unavailable}
		case entry.Exhausted != nil && entry.Exhausted():
			v.Exhausted = true
			v.Result = exhausted()
		default:
			v.Call, v.Result = entry.Prepare(r.Arguments)
			if v.Result.Status != "" {
				continue
			}
			k := key{r.Name, v.Call.Key}
			if e.rejected[k] {
				v.Exhausted = true
				v.Result = exhausted()
				continue
			}
			if cached, found := e.cache[k]; found {
				v.Cached = true
				v.Result = cached
				continue
			}
			if prev, found := unique[k]; found {
				v.shared = prev
				v.Cached = true
				continue
			}
			if !e.Allowed(entry.History) {
				v.Result = tool.Result{Status: "limit", Message: LimitMessage(entry.History)}
				continue
			}
			unique[k] = i
			if entry.History {
				e.History++
			} else {
				e.Used++
			}
		}
	}
	return rows
}
func exhausted() tool.Result {
	return tool.Result{Status: "exhausted", Message: "本轮检索已结束，请使用已有信息。"}
}
func (e *Executor) execute(ctx context.Context, v *Item, round int) {
	start := time.Now()
	defer func() { v.Result.DurationMS = time.Since(start).Milliseconds() }()
	attempt := v.Result.Attempts + 1
	if ctx.Err() != nil {
		return
	}
	if e.attempts.Add(1) > int32(e.MaxAttempts) {
		e.attempts.Add(-1)
		v.Result = tool.Result{Status: "limit", Message: "本轮尝试额度已用完。"}
		return
	}
	child, cancel := context.WithTimeout(ctx, 15*time.Second)
	metrics.From(ctx).Tool()
	v.Result = v.Call.Execute(child, round)
	if child.Err() == context.DeadlineExceeded {
		switch v.Result.Status {
		case "", "failed", "timeout", "canceled", "unavailable", "read_error":
			v.Result = tool.Result{Status: "timeout", Message: "工具调用超时。"}
		}
	}
	cancel()
	v.Result.Attempts = attempt
	if attempt > 1 {
		metrics.From(ctx).ToolRetry()
	}
}
func (e *Executor) retryHistory(ctx context.Context, rows []Item, round int) error {
	if !e.Options.ToolRetryEnabled || e.Attempts() >= e.MaxAttempts {
		return nil
	}
	var jobs []Item
	var indexes []int
	for i, v := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if v.Cached || !v.Entry.History || v.Result.ErrorCode != "temporary_storage" || v.Result.Attempts != 1 {
			continue
		}
		if len(jobs) >= e.MaxAttempts-e.Attempts() {
			break
		}
		if e.Retry != nil {
			if err := e.Retry(v.Tasks); err != nil {
				return err
			}
		}
		v.Result = tool.Result{Attempts: 1}
		jobs = append(jobs, v)
		indexes = append(indexes, i)
	}
	if len(jobs) == 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(200 * time.Millisecond):
	}
	err := e.dispatch(ctx, jobs, round)
	for j, i := range indexes {
		if jobs[j].Result.Status == "" {
			continue
		}
		jobs[j].Result.DurationMS += rows[i].Result.DurationMS
		jobs[j].Result.Attempts = max(1, jobs[j].Result.Attempts)
		rows[i] = jobs[j]
	}
	return err
}
func LimitMessage(history bool) string {
	if history {
		return "本轮历史查找或展开次数已用完。"
	}
	return "本轮工具执行次数已用完。"
}
func (e *Executor) Done(round, rounds int) bool {
	return round+1 >= rounds || (!e.Allowed(false) && !e.Allowed(true))
}

// ErrWorkDeadline distinguishes the final-answer reserve from request cancellation.
var ErrWorkDeadline = errors.New("agent work deadline reached")

type Batch struct {
	Items    []Item
	TimedOut bool
}

func (e *Executor) Run(ctx context.Context, reg tool.Registry, reqs []Request, round int) (Batch, error) {
	rows := e.prepare(reg, reqs)
	err := e.dispatch(ctx, rows, round)
	if err == nil && ctx.Err() == nil {
		err = e.retryHistory(ctx, rows, round)
	}
	ctxErr := ctx.Err()
	expired := ctxErr != nil && context.Cause(ctx) == ErrWorkDeadline
	if err != nil && (!expired || !errors.Is(err, context.DeadlineExceeded)) {
		return Batch{}, err
	}
	if ctxErr != nil && !expired {
		return Batch{}, ctxErr
	}
	// dispatch has joined all workers. Only this goroutine may merge citations and update the cache.
	raw := make([]tool.Result, len(rows))
	for i := range rows {
		v := &rows[i]
		if v.shared >= 0 {
			v.Result = raw[v.shared]
		}
		if expired && v.Result.Status == "" {
			v.Result = tool.Result{Status: "not_started", Message: "工具阶段时间不足，未能开始查询。"}
		}
		if v.Result.Merge != nil {
			apply := v.Result.Merge.Apply
			v.Result.Merge = nil
			apply(&v.Result)
		}
		raw[i] = v.Result
		if v.Result.Status == "read_error" && !v.Result.Retryable && !v.Result.Degraded {
			e.rejected[key{v.Name, v.Call.Key}] = true
		}
		if v.Control == nil && !v.Cached && v.Result.Cacheable() {
			e.cache[key{v.Name, v.Call.Key}] = v.Result
		}
		if v.Call.Bind != nil && v.Result.Status == "ok" {
			v.Result = v.Call.Bind(v.Result)
		}
		v.Result.CallID = v.ID
		v.Result.ToolName = v.Name
		v.Result.TaskIDs = v.Tasks
		v.Result.Classify()
	}
	return Batch{Items: rows, TimedOut: expired}, nil
}

var global = sync.OnceValue(func() chan struct{} {
	return make(chan struct{}, min(128, fallback(config.AgentSettings().Executor.GlobalConcurrency, 12)))
})

func (e *Executor) dispatch(ctx context.Context, rows []Item, round int) error {
	width := 1
	if e.Options.ParallelEnabled {
		width = min(16, fallback(e.Options.Executor.RequestConcurrency, 3))
	}
	slots := make(chan struct{}, width)
	docs := make(chan struct{}, min(width, fallback(e.Options.Executor.DocumentConcurrency, 2)))
	var group sync.WaitGroup
	defer group.Wait()
	for i := range rows {
		v := &rows[i]
		if v.Cached || v.Result.Status != "" {
			continue
		}
		serial := width == 1 || (v.Name == "search_document" && !e.Options.DocumentParallelEnabled)
		if serial {
			group.Wait()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if v.Entry.Exhausted != nil && v.Entry.Exhausted() {
			v.Exhausted = true
			v.Result = exhausted()
			continue
		}
		if e.Notify != nil {
			if err := e.Notify(v.Name, v.Call.Input, v.Call.Progress); err != nil {
				return err
			}
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		pool := global()
		select {
		case pool <- struct{}{}:
		case <-ctx.Done():
			<-slots
			return ctx.Err()
		}
		group.Add(1)
		work := func() {
			defer group.Done()
			defer func() { <-pool; <-slots }()
			if v.Name == "search_document" {
				select {
				case docs <- struct{}{}:
					defer func() { <-docs }()
				case <-ctx.Done():
					return
				}
			}
			e.execute(ctx, v, round)
		}
		if serial {
			work()
		} else {
			go work()
		}
	}
	group.Wait()
	return ctx.Err()
}
