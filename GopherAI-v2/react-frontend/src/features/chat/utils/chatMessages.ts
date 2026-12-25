import type { TaskPlan, ChatProgressState, ChatResult, HistoryMessage, ToolStep, TurnStatus } from '../api/chat'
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
  imageId?: string
  pending?: boolean
  taskPlan?: TaskPlan
  progress?: ChatProgressState
  status?: TurnStatus | 'unknown' | 'unsaved'
  error?: string
  errorCode?: string
  sources?: string[]
  citations?: DocumentCitation[]
  steps?: ToolStep[]
  documentScope?: DocumentScopeRequest
  recovered?: boolean
  sendVersion?: number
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
    } else {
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

export function visiblePlan(message: { taskPlan?: TaskPlan; executionId?: string }) {
  const plan = message.taskPlan
  return plan?.schemaVersion === 1 && typeof plan.status === 'string' && plan.executionId === message.executionId &&
    validTasks(plan.tasks) ? plan : undefined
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

export function turnMessages(result: ChatResult, recovered: boolean): ChatMessage[] {
  const user: ChatMessage = {
    id: result.requestId + ':user',
    messageId: result.userMessageId,
    turnId: result.userMessageId,
    role: 'user',
    requestId: result.requestId,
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
    status: result.status,
    sources: result.sources,
    citations: result.citations,
    steps: result.steps,
    taskPlan: visiblePlan(result),
    recovered,
  }]
}

function isSavedCompletion(message: ChatMessage) {
  return message.messageId !== undefined && message.status === 'completed'
}

function preferMessage(previous: ChatMessage | undefined, incoming: ChatMessage) {
  if (!previous) return incoming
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
  const pageIds = new Set(incoming.map(({ messageId }) => messageId))
  const activeRequests = new Set(current.filter(({ pending }) => pending).map(({ requestId }) => requestId))
  const incompleteRequests = new Set(incoming.filter(({ requestId, status }) => requestId && status !== 'completed')
    .map(({ requestId }) => requestId))
  const inFlight = current.filter((message) =>
    (message.sendVersion ?? 0) > startedAt || activeRequests.has(message.requestId))
  const sentAgain = new Set(incoming.filter(({ requestId, status, role }) =>
    requestId && role === 'user' && status !== 'stopped').map(({ requestId }) => requestId))
  const retained = current.filter((message) =>
    !(message.role === 'assistant' && message.status === 'stopped' && sentAgain.has(message.requestId)) &&
    (older || pageIds.has(message.messageId) ||
    message.messageId === undefined || message.recovered || message.status === 'processing' ||
    (isSavedCompletion(message) && incompleteRequests.has(message.requestId)) ||
    (auto && (message.status === 'failed' || message.status === 'unknown'))))
  if (older && !auto) return mergeMessages(incoming, retained)
  return mergeMessages(mergeMessages(retained, incoming), inFlight)
}

export function replaceTurn(thread: ChatMessage[], requestId: string, messages: ChatMessage[]) {
  if (thread.some((message) => message.requestId === requestId && isSavedCompletion(message)) &&
      !messages.some(isSavedCompletion)) return thread
  const otherTurns = thread.filter((message) => message.requestId !== requestId)
  const completed = thread.filter((message) => message.requestId === requestId && isSavedCompletion(message))
  return mergeMessages(otherTurns, mergeMessages(completed, messages))
}
