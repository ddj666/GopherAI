import type { CSSProperties } from 'react'
import type { ToolStep } from '../api/chat'

const names: Record<string, string> = {
  search_document: '查资料',
  get_weather: '查天气',
  expand_turn: '查早期对话',
  describe_image: '查图片',
  search_history: '搜索早期对话',
}

export function ToolSteps({ steps, live }: { steps: ToolStep[]; live: boolean }) {
  if (steps.length === 0) return null
  const completed = steps.filter(({ status }) => status === 'ok').length
  return (
    <details className="turn-tool-details" open={live}>
      <summary>{completed === steps.length ? '已完成 ' + completed + ' 个步骤' : '工具步骤（' + steps.length + '）'}</summary>
      <ol className="turn-steps" aria-label="工具步骤">
        {steps.map((step, index) => (
          <li key={step.stepId ?? index} className={'turn-step' + (step.status === 'failed' ? ' is-failed' : '')}
            style={{ '--i': index } as CSSProperties}>
            <strong className="turn-step-name">{names[step.name] ?? step.name}</strong>
            {step.input && <span className="turn-step-input">{step.input}</span>}
            {step.status === 'failed' && <span className="turn-step-output">失败</span>}
            {step.status === 'ok' && step.output && <span className="turn-step-output">{step.output}</span>}
          </li>
        ))}
      </ol>
    </details>
  )
}
