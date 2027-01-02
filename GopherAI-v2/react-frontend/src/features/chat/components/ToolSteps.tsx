import type { ToolStep } from '../api/chat'

import { outcomeLabel, toolLabel } from '../utils/executionPresentation'

export function ToolSteps({ steps, live }: { steps: ToolStep[]; live: boolean }) {
  return (
    <ol className="turn-steps" data-live={live} aria-label="工具步骤">
      {steps.map((step, index) => (
        <li key={step.stepId ?? index} className={'turn-step' + (step.status === 'failed' ? ' is-failed' : '')}>
          <strong className="turn-step-name">{toolLabel(step.name)}</strong>
          {step.input && <span className="turn-step-input">{step.input}</span>}
          {(step.status !== 'ok' || step.outcome) && <span>{outcomeLabel(step.status, step.outcome, step.errorCode)}</span>}
          {step.output && <span className="turn-step-output">{step.output}</span>}
        </li>
      ))}
    </ol>
  )
}
