import { useEffect, useState } from 'react'
import type { ActiveStep, ChatProgressState } from '../api/chat'

import { stepLabel } from '../utils/activeSteps'

function StepList({ steps }: { steps: ActiveStep[] }) {
  return <ol className="active-tools">{steps.map(step =>
    <li key={step.stepId} data-step-id={step.stepId}>
      <bdi>{stepLabel(step)}</bdi> · <span>{step.status === 'checking' ? '核验中' : '执行中'}</span>
    </li>)}</ol>
}

export function ChatProgress({ progress, steps }: { progress?: ChatProgressState; steps?: ActiveStep[] }) {
  const [ready, setReady] = useState(false)
  // The parent remounts for a new execution. Frequent updates never restart this timer.
  useEffect(() => {
    const timer = window.setTimeout(() => setReady(true), 180)
    return () => window.clearTimeout(timer)
  }, [])
  if (!ready && (progress?.phase === 'reviewing' || progress?.phase === 'verifying')) return null
  const active = ready && steps?.length ? steps : undefined
  if (active) {
    const checking = active.filter(step => step.status === 'checking').length
    const label = active.length + ' 项操作' + (checking ? '，' + checking + ' 项核验中' : '执行中')
    return <div className="active-progress">
      <div className="active-wide" role="status"><StepList steps={active} /></div>
      <details className="active-compact">
        <summary><span role="status">{label}</span></summary>
        <StepList steps={active} />
      </details>
    </div>
  }
  return (
    <p className="turn-status-text" role="status" data-phase={ready ? progress?.phase : undefined}>
      <span className="turn-status-dot" aria-hidden="true" />
      {(ready && progress?.message) || '正在准备回答'}…
    </p>
  )
}
