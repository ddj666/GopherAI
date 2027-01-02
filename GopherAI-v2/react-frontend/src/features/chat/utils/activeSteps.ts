import type { ChatStreamHandler } from '../api/readChatStream'
import { mergeStep } from './mergeStep.ts'
import { validTaskPlan, type ChatMessage } from './chatMessages.ts'
import type { LiveSteps, ProgressResult, TaskPlan } from '../api/chat'

type Update = LiveSteps & { executionId?: string; statusOnly?: boolean }

// Missing means an old endpoint or a plan event. An explicit [] clears the list.
export function activeUpdate(current: Update, next: Update, finished: { stepId?: string }[] = []): LiveSteps | null {
  if (next.statusOnly || (next.executionId && current.executionId && next.executionId !== current.executionId)) return null
  const { activeSteps, revision } = next
  if (activeSteps === undefined && revision === undefined) return {}
  if (!Number.isSafeInteger(revision) || !revision || revision <= (current.revision ?? 0)) return null
  if (activeSteps === undefined) return { revision }
  if (!Array.isArray(activeSteps)) return null
  const ids = new Set(finished.map(step => step.stepId))
  const visible = activeSteps.filter(step => {
    if (!step || typeof step.stepId !== 'string' || !step.stepId || ids.has(step.stepId) ||
      typeof step.message !== 'string' || typeof step.type !== 'string' ||
      (step.status !== 'running' && step.status !== 'checking')) return false
    ids.add(step.stepId)
    return true
  })
  return { revision, activeSteps: visible }
}

export function stepLabel(step: { type: string; message: string }): string {
  if (step.type === 'calculate') return '计算'
  if (step.type === 'get_weather') return step.message.replace(/^正在查询(?=.+天气$)/, '')
  return step.message === '正在查找相关资料' ? '查找相关资料' : step.message
}

type Current = Update & { taskPlan?: TaskPlan }

export function advancesPlan(current: Current, plan?: TaskPlan) {
  const prior = current.taskPlan
  return validTaskPlan(plan, current.executionId) &&
    Number.isSafeInteger(plan.sequence) && Number.isSafeInteger(plan.planVersion) &&
    (!prior || prior.executionId !== current.executionId ||
      (plan.sequence > prior.sequence && plan.planVersion >= prior.planVersion))
}

export function progressUpdate(current: Current, next: ProgressResult) {
  const live = activeUpdate(current, next, next.steps)
  if (!live) return null
  return { ...live, progress: next.progress, steps: next.steps,
    taskPlan: advancesPlan(current, next.taskPlan) ? next.taskPlan : current.taskPlan }
}

type ToolEvent = Extract<Parameters<ChatStreamHandler>[0], { type: 'progress' | 'step' }>

export function streamUpdate(reply: ChatMessage, event: ToolEvent) {
  if (event.type === 'step') {
    const { step } = event
    return {
      progress: step.stepId && reply.progress?.stepId === step.stepId ? undefined : reply.progress,
      activeSteps: reply.activeSteps?.filter(item => item.stepId !== step.stepId),
      steps: mergeStep(reply.steps, step),
    }
  }
  const { progress } = event
  if (progress.taskPlan && !advancesPlan(reply, progress.taskPlan)) return null
  const live = activeUpdate(reply, progress, reply.steps)
  return live && { ...live, progress, taskPlan: progress.taskPlan ?? reply.taskPlan }
}
