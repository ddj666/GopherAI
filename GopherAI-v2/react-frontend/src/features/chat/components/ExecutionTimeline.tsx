import type { ExecutionSummary, ToolStep } from '../api/chat'
import { duration, outcomeLabel, stageLabel, toolLabel } from '../utils/executionPresentation'

export function ExecutionTimeline({ data, steps }: { data: ExecutionSummary; steps: ToolStep[] }) {
  const t = data.timing
  const marks = [
    ['候选首字', t?.firstCandidateMs], ['首段就绪', t?.firstVerifiedMs], ['首段写入', t?.firstWrittenMs],
  ] as const
  const tools = [...(data.toolTimings ?? [])].sort((a, b) => a.startMs - b.startMs)
  return <>
    {t && marks.some(([, ms]) => ms != null) && <ol className="execution-marks" aria-label="交付时间线">
      {marks.filter(([, ms]) => ms != null).sort((a, b) => a[1]! - b[1]!).map(([name, ms]) =>
        <li key={name}>{name}<b>{duration(ms)}</b></li>)}
    </ol>}
    {!!data.groups?.length && <ul className="execution-rows" aria-label="模型调用明细">
      {data.groups.map(g => <li key={g.stage}>
        <span>{stageLabel(g.stage)} · {g.calls} 次</span>
        <span>输入 {g.inputTokens ?? '未记录'} · 输出 {g.outputTokens ?? '未记录'}</span>
        <span>{duration(g.elapsedMs)}</span>
      </li>)}
    </ul>}
    {!!tools.length && <ol className="execution-rows" aria-label="工具执行明细">
      {tools.map((sample, i) => {
        const step = steps.find(s => s.stepId === sample.stepId)
        const label = outcomeLabel(sample.state, sample.outcome)
        return <li key={i}>
          <span>{toolLabel(step?.name ?? '')}{sample.attempt > 1 && ' · 第 ' + sample.attempt + ' 次'}
            {label && ' · ' + label}</span>
          <span>开始于 {duration(sample.startMs)}{sample.reused ? ' · 复用 ' + sample.reused + ' 次' : ''}</span>
          <span>{duration(sample.durationMs)}</span>
        </li>
      })}
    </ol>}
  </>
}
