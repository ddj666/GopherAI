package config

import (
	"fmt"
	"github.com/BurntSushi/toml"
	"math"
	"strings"
)

// Missing fields use runtime defaults so existing installations can upgrade in place.
func validateAgent(a AgentConfig, meta toml.MetaData) error {
	if a.PrefixCache.AppendStageContext && !a.PrefixCache.StableInstructions {
		return fmt.Errorf("agent.prefixCache.appendStageContext requires stableInstructions")
	}
	b, m, e, p := a.Budget, a.Model, a.Executor, a.Planner
	for _, field := range []struct {
		path         string
		value, limit int
	}{
		{"agent.maxRounds", a.MaxRounds, 100},
		{"agent.maxExecutions", a.MaxExecutions, 100},
		{"agent.maxHistoryExecutions", a.MaxHistoryExecutions, 100},
		{"agent.maxCallsPerRound", a.MaxCallsPerRound, 100},
		{"agent.requestTimeoutSeconds", a.RequestTimeoutSeconds, 3600},
		{"agent.finalReserveSeconds", a.FinalReserveSeconds, 3600},
		{"agent.budget.contextTokens", b.ContextTokens, 10000000},
		{"agent.budget.outputReserve", b.OutputReserve, 10000000},
		{"agent.budget.safetyReserve", b.SafetyReserve, 10000000},
		{"agent.budget.normalInputTokens", b.NormalInputTokens, 10000000},
		{"agent.budget.normalOutputTokens", b.NormalOutputTokens, 10000000},
		{"agent.budget.longOutputTokens", b.LongOutputTokens, 10000000},
		{"agent.budget.summaryOutputTokens", b.SummaryOutputTokens, 10000000},
		{"agent.budget.plannedInputTokens", b.PlannedInputTokens, 10000000},
		{"agent.budget.plannedOutputTokens", b.PlannedOutputTokens, 10000000},
		{"agent.model.maxAttempts", m.MaxAttempts, 2},
		{"agent.model.maxConcurrency", m.MaxConcurrency, 128},
		{"agent.model.imageConcurrency", m.ImageConcurrency, 128},
		{"agent.model.summaryConcurrency", m.SummaryConcurrency, 128},
		{"agent.model.retryBaseDelayMs", m.RetryBaseDelayMs, 60000},
		{"agent.model.retryMaxDelayMs", m.RetryMaxDelayMs, 60000},
		{"agent.executor.requestConcurrency", e.RequestConcurrency, 16},
		{"agent.executor.globalConcurrency", e.GlobalConcurrency, 128},
		{"agent.executor.weatherPoolSize", e.WeatherPoolSize, 128},
		{"agent.executor.documentConcurrency", e.DocumentConcurrency, 128},
		{"agent.executor.maxNormalAttempts", e.MaxNormalAttempts, 100},
		{"agent.executor.maxPlannedAttempts", e.MaxPlannedAttempts, 100},
		{"agent.planner.maxTasks", p.MaxTasks, 8},
		{"agent.planner.maxRounds", p.MaxRounds, 100},
		{"agent.planner.maxExecutions", p.MaxExecutions, 100},
		{"agent.planner.maxReplans", p.MaxReplans, 2},
		{"agent.planner.maxNoProgressRounds", p.MaxNoProgressRounds, 100},
	} {
		if field.value < 0 || field.value > field.limit || field.value == 0 && meta.IsDefined(strings.Split(field.path, ".")...) {
			return fmt.Errorf("%s 应在 1 到 %d 之间", field.path, field.limit)
		}
	}
	if m.RetryJitter < 0 || m.RetryJitter > 1 || math.IsNaN(m.RetryJitter) {
		return fmt.Errorf("agent.model.retryJitter 应在 0 到 1 之间")
	}
	n := func(v, d int) int {
		if v == 0 {
			return d
		}
		return v
	}
	if n(a.RequestTimeoutSeconds, 120) <= n(a.FinalReserveSeconds, 20) {
		return fmt.Errorf("agent 请求时限必须大于最终回答预留时间")
	}
	if n(m.RetryBaseDelayMs, 200) > n(m.RetryMaxDelayMs, 2000) {
		return fmt.Errorf("模型重试的初始等待不能超过最大等待")
	}
	if n(e.RequestConcurrency, 3) > n(e.GlobalConcurrency, 12) {
		return fmt.Errorf("单请求并发不能超过全局并发")
	}
	out := max(n(b.OutputReserve, 3500), n(b.LongOutputTokens, 6000))
	if n(b.ContextTokens, 32000) <= max(out, n(b.SummaryOutputTokens, 3500))+n(b.SafetyReserve, 1500) || n(b.NormalOutputTokens, 12000) < out || n(b.PlannedOutputTokens, 20000) < out {
		return fmt.Errorf("agent.budget 无法容纳安全余量或最终输出")
	}
	if n(b.PlannedInputTokens, 160000) < n(b.NormalInputTokens, 96000) || n(b.PlannedOutputTokens, 20000) < n(b.NormalOutputTokens, 12000) || n(e.MaxPlannedAttempts, 22) < n(e.MaxNormalAttempts, 12) || n(p.MaxRounds, 8) < n(a.MaxRounds, 5) || n(p.MaxExecutions, 8) < n(a.MaxExecutions, 3) {
		return fmt.Errorf("规划额度不能低于普通额度")
	}
	return nil
}
