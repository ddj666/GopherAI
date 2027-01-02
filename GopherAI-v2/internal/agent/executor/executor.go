package executor

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/tool"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type Request struct {
	StepID              string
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

// Pending follows the order of the admitted targets. Keys are local to a tool.
type Reservation struct {
	Pending []tool.TargetKey
	Ready   bool
}

func (r Reservation) Includes(name string) bool {
	return slices.ContainsFunc(r.Pending, func(k tool.TargetKey) bool { return k.Tool == name })
}

// A cache hit can reuse a read that produced no evidence. The timing
// origin must never confer an evidence identity on an empty result.
type cacheEntry struct {
	tool.Result
	origin string
}

type Executor struct {
	Returned                                              func(string) error
	Reservation                                           Reservation
	rejected                                              map[key]bool
	Retry                                                 func([]string) error
	cache                                                 map[key]cacheEntry
	Used, History, Max, MaxHistory, PerRound, MaxAttempts int
	attempts                                              atomic.Int32
	Options                                               config.AgentConfig
	Notify                                                func(string, string, string, string) error
}

func fallback(n, d int) int {
	if n < 1 {
		return d
	}
	return n
}
func New(c config.AgentConfig) *Executor {
	return &Executor{rejected: make(map[key]bool), Options: c, cache: make(map[key]cacheEntry), Max: fallback(c.MaxExecutions, 3), MaxHistory: fallback(c.MaxHistoryExecutions, 3), PerRound: fallback(c.MaxCallsPerRound, 4), MaxAttempts: fallback(c.Executor.MaxNormalAttempts, 12)}
}

// RetireTask drops reusable raw results, never the records already held by
// other owners. A changed dependency requires a fresh execution identity.
// Only the loop calls this between batches. It does not refund any budget.
func (e *Executor) RetireTask(id string) {
	for key, result := range e.cache {
		if slices.Contains(result.TaskIDs, id) {
			delete(e.cache, key)
		}
	}
}

func (e *Executor) Attempts() int { return int(e.attempts.Load()) }
func (e *Executor) Allowed(history bool) bool {
	if history {
		return e.History < e.MaxHistory
	}
	return e.Used < e.Max
}
func (r Reservation) Protects(remaining int) bool {
	return remaining > 0 && remaining <= len(r.Pending)
}
func (e *Executor) prepare(reg tool.Registry, reqs []Request) []Item {
	rows := make([]Item, len(reqs))
	unique := map[key]int{}
	reserve, before := e.Reservation, e.Used
	reserve.Pending = slices.Clone(reserve.Pending)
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
			if cached, found := e.cache[k]; found && !entry.Contract.NoCache {
				v.Cached = true
				v.Result = cached.Result
				continue
			}
			if prev, found := unique[k]; found && !entry.Contract.NoCache {
				v.shared = prev
				v.Cached = true
				continue
			}
			if !e.Allowed(entry.History) {
				v.Result = tool.Result{Status: "limit", Message: LimitMessage(entry.History)}
				continue
			}
			if !entry.History && len(reserve.Pending) > 0 {
				index := slices.IndexFunc(reserve.Pending, func(k tool.TargetKey) bool { return r.Name == k.Tool && (k.Key == "" || k.Key == v.Call.Key.Text) })
				if index >= 0 {
					reserve.Pending = slices.Delete(reserve.Pending, index, index+1)
				} else if reserve.Protects(e.Max-e.Used) && (reserve.Ready || e.Used > before) {
					v.Result = tool.Result{Status: "limit", Message: "保留剩余额度给已确认的查询目标。"}
					continue
				}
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

	attempt := v.Result.Attempts + 1
	if ctx.Err() != nil {
		return
	}
	child, cancel := context.WithTimeout(ctx, 15*time.Second)
	metrics.From(ctx).Tool()
	defer func() {
		d := time.Since(start)
		v.Result.DurationMS = d.Milliseconds()
		status := v.Result.Status
		state, outcome := tool.Outcome(status)
		if state != "ok" && ctx.Err() != nil {
			state, outcome = "canceled", ""
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				state = "timeout"
			}
		}
		metrics.From(ctx).ToolElapsed(v.StepID, attempt, start, d, state, outcome)
	}()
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
func (e *Executor) Spent() bool {
	return !e.Allowed(false) && !e.Allowed(true)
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
		if !v.Cached && v.Control == nil && v.Result.Status == "ok" {
			v.Result.OriginStepID = v.StepID
		}
		if v.Cached && v.Result.Attempts > 0 {
			origin := e.cache[key{v.Name, v.Call.Key}].origin
			if v.shared >= 0 {
				origin = rows[v.shared].StepID
			}
			metrics.From(ctx).Reuse(origin)
		}
		raw[i] = v.Result
		if v.Result.Status == "read_error" && !v.Result.Retryable && !v.Result.Degraded {
			e.rejected[key{v.Name, v.Call.Key}] = true
		}
		if v.Control == nil && !v.Entry.Contract.NoCache && v.Result.Cacheable() {
			k := key{v.Name, v.Call.Key}
			cached := cacheEntry{v.Result, v.StepID}
			if v.Cached {
				cached = e.cache[k]
			} else {
				cached.TaskIDs = nil
			}
			// Track both same-batch aliases and later hits. TaskIDs in the
			// result returned to the model are assigned independently below.
			for _, id := range v.Tasks {
				if !slices.Contains(cached.TaskIDs, id) {
					cached.TaskIDs = append(cached.TaskIDs, id)
				}
			}
			e.cache[k] = cached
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

func (e *Executor) dispatch(ctx context.Context, rows []Item, round int) (err error) {
	width := 1
	if e.Options.ParallelEnabled {
		width = min(16, fallback(e.Options.Executor.RequestConcurrency, 3))
	}
	slots := make(chan struct{}, width)
	docs := make(chan struct{}, min(width, fallback(e.Options.Executor.DocumentConcurrency, 2)))
	var group sync.WaitGroup
	// One event writer, even when a tool returns while the next one is admitted.
	// A bounded queue lets workers release the global slots without waiting for SSE.
	type notice struct {
		id    string
		start *Item
		ack   chan error
	}
	var events chan notice
	if e.Returned != nil && len(rows) > 0 {
		events = make(chan notice, len(rows))
		done := make(chan error, 1)
		go func() {
			var first error
			for n := range events {
				if first == nil {
					if n.start != nil {
						v := n.start
						first = e.Notify(v.StepID, v.Name, v.Call.Input, v.Call.Progress)
					} else {
						first = e.Returned(n.id)
					}
				}
				if n.ack != nil {
					n.ack <- first
				}
			}
			done <- first
		}()
		defer func() {
			close(events)
			if result := <-done; err == nil {
				err = result
			}
		}()
	}
	defer group.Wait()
	for i := range rows {
		v := &rows[i]
		if v.Cached || v.Result.Status != "" {
			continue
		}
		serial := width == 1 || (v.Entry.Contract.Category == tool.Documents && !e.Options.DocumentParallelEnabled)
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
		document := v.Entry.Contract.Category == tool.Documents
		release := func() {
			if document {
				<-docs
			}
			<-pool
			<-slots
		}
		if document {
			select {
			case docs <- struct{}{}:
			case <-ctx.Done():
				<-pool
				<-slots
				return ctx.Err()
			}
		}
		// Notifications are serialized on the dispatcher, after admission.
		if err := ctx.Err(); err != nil {
			release()
			return err
		}

		if e.Attempts() >= e.MaxAttempts {
			release()
			v.Result = tool.Result{Status: "limit", Message: "本轮尝试额度已用完。"}
			continue
		}
		if e.Notify != nil && v.Result.Attempts == 0 {
			var notifyErr error
			if events == nil {
				notifyErr = e.Notify(v.StepID, v.Name, v.Call.Input, v.Call.Progress)
			} else {
				ack := make(chan error, 1)
				events <- notice{start: v, ack: ack}
				notifyErr = <-ack
			}
			if notifyErr != nil {
				release()
				return notifyErr
			}
		}
		e.attempts.Add(1)
		group.Add(1)
		work := func() {
			defer group.Done()
			defer release()
			e.execute(ctx, v, round)
			if events != nil && ctx.Err() == nil && !(v.Entry.History && e.Options.ToolRetryEnabled && v.Result.ErrorCode == "temporary_storage" && v.Result.Attempts == 1) {
				events <- notice{id: v.StepID}
			}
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
