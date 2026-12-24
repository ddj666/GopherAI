import type { ToolStep } from '../api/chat'

const names: Record<string, string> = {
  search_document: '查资料',
  get_weather: '查天气',
  expand_turn: '查看早期对话',
  describe_image: '查图片',
  search_history: '搜索早期对话',
}

export function ToolSteps({ steps, live }: { steps: ToolStep[]; live: boolean }) {
  return (
    <ol className="turn-steps" data-live={live} aria-label="工具步骤">
      {steps.map((step, index) => (
        <li key={step.stepId ?? index} className={'turn-step' + (step.status === 'failed' ? ' is-failed' : '')}>
          <strong className="turn-step-name">{Object.hasOwn(names, step.name) ? names[step.name] : step.name}</strong>
          {step.input && <span className="turn-step-input">{step.input}</span>}
          {step.status !== 'ok' && <span>{step.status === 'failed' ? '失败' : '已停止'}</span>}
          {step.output && <span className="turn-step-output">{step.output}</span>}
        </li>
      ))}
    </ol>
  )
}
