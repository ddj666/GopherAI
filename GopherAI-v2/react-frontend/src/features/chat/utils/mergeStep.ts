import type { ToolStep } from '../api/chat'

// The caller has already matched the request and execution.
export function mergeStep(steps: ToolStep[] = [], step: ToolStep): ToolStep[] {
  const index = step.stepId ? steps.findIndex(item => item.stepId === step.stepId) : -1
  if (index < 0) return [...steps, step]
  return steps.map((old, i) => i === index ? step : old)
}
