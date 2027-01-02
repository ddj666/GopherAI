import type { TaskPlan, ChatProgressState, ChatRequest, ChatResult, HistoryMessage, ToolStep, TurnStatus } from '../api/chat'
import type { DocumentCitation } from '../../citations/types'
import type { ImageDimensions } from '../../images/api/images'
import type { DocumentScopeRequest } from '../../documents/api/documents'

export interface ChatMessage extends ImageDimensions {
  id: string
  messageId?: number
  turnId?: number
  role: 'user' | 'assistant'
  content: string
  requestId?: string
  executionId?: string
  imageId?: string
  pending?: boolean
  taskPlan?: TaskPlan
  progress?: ChatProgressState
  activeSteps?: ChatProgressState['activeSteps']
  revision?: number
  status?: TurnStatus | 'unknown' | 'unsaved'
  error?: string
  errorCode?: string
  sources?: string[]
  citations?: DocumentCitation[]
  steps?: ToolStep[]
  documentScope?: DocumentScopeRequest
  recovered?: boolean
  sendVersion?: number
  sentAt?: number
}

export function initialMessages(request: ChatRequest, previous?: ChatMessage) {
  const { requestId, executionId } = request
  const userMessage: ChatMessage = {
    id: requestId + ':user', role: 'user', requestId, executionId, content: request.question, imageId: request.imageId,
    messageId: previous?.messageId, turnId: previous?.turnId,
    imageWidth: previous?.imageWidth, imageHeight: previous?.imageHeight,
    documentScope: request.documentScope,
  }
  const reply: ChatMessage = {
    id: requestId + ':assistant', role: 'assistant', requestId, executionId, content: '', pending: true,
    turnId: userMessage.turnId,
  }
  return { userMessage, reply }
}

export interface Turn {
  /** React key：requestId ?? String(turnId) ?? id。turnId 在流式 start 事件之后才到，不能拿它当 key。 */
  key: string
  turnId?: number
  requestId?: string
  question?: ChatMessage
  answer?: ChatMessage
}

export const emptyThread: ChatMessage[] = []

function turnGroupKey(message: ChatMessage) {
  if (message.turnId !== undefined) return 'turn:' + message.turnId
  if (message.requestId) return 'request:' + message.requestId
  return 'message:' + message.id
}

/** 把排序好的消息按「一问一答」分组。同一轮里 user 与 assistant 共享 turnId（历史）或 requestId（发送中）。 */
export function groupTurns(messages: ChatMessage[]): Turn[] {
  const turns = new Map<string, Turn>()
  for (const message of messages) {
    const group = turnGroupKey(message)
    let turn = turns.get(group)
    if (!turn) {
      turn = {
        key: message.requestId || (message.turnId === undefined ? message.id : String(message.turnId)),
        turnId: message.turnId,
        requestId: message.requestId,
      }
      turns.set(group, turn)
    }
    if (message.role === 'user') {
      turn.question ??= message
      if (turn.answer && !sameExecution(turn.question, turn.answer)) turn.answer = undefined
    } else if (!turn.question || sameExecution(turn.question, message)) {
      turn.answer = message
    }
  }
  return [...turns.values()]
}

function requestMessageKey(message: ChatMessage) {
  return message.requestId === undefined ? message.id : message.requestId + ':' + message.role
}

export function validTasks(tasks: TaskPlan['tasks']) {
  return Array.isArray(tasks) && tasks.length > 0 && tasks.length <= 8 && tasks.every(task =>
    task && typeof task.id === 'string' && typeof task.name === 'string' && typeof task.status === 'string' &&
    (task.sourceIds === undefined || (Array.isArray(task.sourceIds) && task.sourceIds.every(id => typeof id === 'string'))))
}

export function validTaskPlan(plan: TaskPlan | undefined, executionId?: string): plan is TaskPlan {
  return plan?.schemaVersion === 1 && typeof plan.status === 'string' && plan.executionId === executionId &&
    validTasks(plan.tasks)
}

export function visiblePlan(message: { taskPlan?: TaskPlan; executionId?: string }) {
  return validTaskPlan(message.taskPlan, message.executionId) ? message.taskPlan : undefined
}

export function fromHistory(item: HistoryMessage): ChatMessage {
  const role = item.is_user ? 'user' : 'assistant'
  return {
    id: item.requestId ? item.requestId + ':' + role : String(item.id),
    messageId: item.id,
    turnId: item.turnId,
    role,
    content: item.content,
    requestId: item.requestId,
    executionId: item.executionId,
    imageId: item.imageId,
    imageWidth: item.imageWidth,
    imageHeight: item.imageHeight,
    status: item.status,
    error: item.message,
    errorCode: item.errorCode,
    sources: item.sources,
    citations: item.citations,
    steps: item.steps,
    taskPlan: visiblePlan(item),
  }
}

export function unconfirmedMessages(question: ChatMessage, partial?: ChatMessage): ChatMessage[] {
  const user: ChatMessage = { ...question, status: question.status === 'unsaved' ? 'unsaved' : 'unknown' }
  if (!user.requestId || !user.executionId || !partial?.content || !sameExecution(user, partial)) return [user]
  return [user, { ...partial, turnId: user.turnId ?? partial.turnId, pending: false, status: user.status,
    progress: undefined, activeSteps: undefined, steps: user.steps ?? partial.steps, taskPlan: user.taskPlan ?? partial.taskPlan }]
}

export function finalTurnMessages(result: ChatResult, partial: ChatMessage | undefined, recovered: boolean) {
  const messages = turnMessages(result, recovered)
  if (!result.replyId && partial?.content && partial.requestId === result.requestId &&
      partial.executionId === result.executionId && (result.status === 'stopped' || result.status === 'failed')) {
    messages.push({ ...partial, pending: false, progress: undefined, activeSteps: undefined,
      status: result.status, recovered, steps: result.steps ?? partial.steps, taskPlan: messages[0]?.taskPlan })
  }
  return messages
}

export function turnMessages(result: ChatResult, recovered: boolean): ChatMessage[] {
  const user: ChatMessage = {
    id: result.requestId + ':user',
    messageId: result.userMessageId,
    turnId: result.userMessageId,
    role: 'user',
    requestId: result.requestId,
    executionId: result.executionId,
    content: result.question,
    imageId: result.imageId,
    imageWidth: result.imageWidth,
    imageHeight: result.imageHeight,
    status: result.status,
    error: result.message,
    errorCode: result.errorCode,
    // 没有保存成功时回答不存在，步骤挂在提问上，失败态也能看到 02 / 步骤。
    steps: result.replyId ? undefined : result.steps,
    taskPlan: result.replyId ? undefined : visiblePlan(result),
    recovered,
  }
  if (!result.replyId) return [user]
  return [user, {
    id: result.requestId + ':assistant',
    messageId: result.replyId,
    turnId: result.userMessageId,
    role: 'assistant',
    content: result.Information ?? '',
    requestId: result.requestId,
    executionId: result.executionId,
    status: result.status,
    sources: result.sources,
    citations: result.citations,
    steps: result.steps,
    taskPlan: visiblePlan(result),
    recovered,
  }]
}

function sameExecution(a: ChatMessage, b: ChatMessage) {
  return a.requestId === b.requestId && (a.executionId ?? '') === (b.executionId ?? '')
}

function isSavedCompletion(message: ChatMessage) {
  return message.messageId !== undefined && message.status === 'completed'
}

function preferMessage(previous: ChatMessage | undefined, incoming: ChatMessage) {
  if (!previous || !sameExecution(previous, incoming)) return incoming
  const preferred = isSavedCompletion(previous) && !isSavedCompletion(incoming) ? previous : incoming
  return {
    ...preferred,
    recovered: preferred.recovered || previous.recovered || incoming.recovered,
  }
}

function compareMessages(left: ChatMessage, right: ChatMessage) {
  const leftTurn = left.turnId ?? left.messageId
  const rightTurn = right.turnId ?? right.messageId
  if (leftTurn === undefined) return rightTurn === undefined ? 0 : 1
  if (rightTurn === undefined) return -1
  return leftTurn - rightTurn || Number(left.role === 'assistant') - Number(right.role === 'assistant') ||
    (left.messageId ?? 0) - (right.messageId ?? 0)
}

export function mergeMessages(previous: ChatMessage[], incoming: ChatMessage[]) {
  const saved = new Map<number, ChatMessage>()
  const temporary = new Map<string, ChatMessage>()
  for (const messages of [previous, incoming]) {
    for (const message of messages) {
      if (message.messageId === undefined) {
        temporary.set(requestMessageKey(message), message)
      } else {
        saved.set(message.messageId, preferMessage(saved.get(message.messageId), message))
      }
    }
  }
  for (const message of saved.values()) temporary.delete(requestMessageKey(message))
  return [...saved.values(), ...temporary.values()].sort(compareMessages)
}

export function mergeHistory(
  current: ChatMessage[], incoming: ChatMessage[], older: boolean, startedAt: number, auto = false,
) {
  // Only a fresh head/changed snapshot can supersede a cached execution.
  // UUIDs are identities, not clocks. Older pages may supply half a turn.
  const prepend = older && !auto
  const locked = new Set<string>()
  const existing = new Map<string, ChatMessage>()
  for (const message of current) {
    if (!message.requestId) continue
    existing.set(message.requestId, message)
    if (message.pending || (message.sendVersion ?? 0) > startedAt || isSavedCompletion(message)) {
      locked.add(message.requestId)
    }
  }
  const replacements = new Map<string, ChatMessage>()
  const accepted = incoming.filter(message => {
    const id = message.requestId
    if (!id) return true
    const local = existing.get(id)
    if (locked.has(id)) {
      // Allow a second page to fill in the other half of a saved completion.
      return !!local && isSavedCompletion(local) && isSavedCompletion(message) && sameExecution(local, message)
    }
    if (local && !sameExecution(local, message)) {
      if (prepend || !message.executionId) return false
      replacements.set(id, message)
    }
    return true
  })
  const pageIds = new Set(accepted.map(message => message.messageId))
  const requested = new Set(incoming.map(message => message.requestId))
  const retained = current.filter(message => {
    const id = message.requestId
    if (id && replacements.has(id) && !sameExecution(message, replacements.get(id)!)) return false
    return older || pageIds.has(message.messageId) || message.messageId === undefined ||
      message.recovered || message.status === 'processing' || message.pending ||
      (message.sendVersion ?? 0) > startedAt || (id && locked.has(id) && requested.has(id)) ||
      (auto && (message.status === 'failed' || message.status === 'unknown'))
  })
  return prepend ? mergeMessages(accepted, retained) : mergeMessages(retained, accepted)
}

export function replaceTurn(thread: ChatMessage[], requestId: string, messages: ChatMessage[]) {
  if (thread.some((message) => message.requestId === requestId && isSavedCompletion(message)) &&
      !messages.some(isSavedCompletion)) return thread
  // Manual checks may reattach without a partial in the new task.
  const [question, reply] = messages
  if (question?.executionId && question.requestId === requestId && !reply?.content &&
      (question.status === 'unknown' || (question.status === 'processing' && reply?.pending))) {
    const prior = thread.find(m => m.role === 'assistant' && (m.pending || m.status === 'unknown') && sameExecution(m, question))
    if (prior?.content) {
      messages = reply ? [question, { ...reply, content: prior.content, steps: reply.steps ?? prior.steps,
        taskPlan: reply.taskPlan ?? prior.taskPlan }] : unconfirmedMessages(question, prior)
    }
  }
  const otherTurns = thread.filter((message) => message.requestId !== requestId)
  const completed = thread.filter((message) => message.requestId === requestId && isSavedCompletion(message))
  return mergeMessages(otherTurns, mergeMessages(completed, messages))
}
