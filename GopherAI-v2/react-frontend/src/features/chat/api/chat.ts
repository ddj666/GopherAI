import { api, checkResult, type ApiResult } from '../../../shared/api/client'
import { readChatStream, type ChatStreamHandler } from './readChatStream'
import type { DocumentScopeRequest } from '../../documents/api/documents'
import type { DocumentCitation } from '../../citations/types'
import type { ImageDimensions } from '../../images/api/images'
import { getToken, handleUnauthorized } from '../../../shared/api/credentials'

export type TurnStatus = 'processing' | 'completed' | 'failed' | 'stopped'

/** 一次工具调用的展示记录：由后端 SSE 的 step 帧或历史消息带来。 */
export interface ToolStep {
  errorCode?: string
  stepId?: string
  sourceRef?: string
  name: string
  input: string
  output: string
  status: 'ok' | 'failed' | 'stopped'
}

export interface TaskPlan {
  schemaVersion: number
  executionId: string
  goal?: string
  sequence: number
  planVersion: number
  status: string
  tasks: {
    id: string
    name: string
    status: string
    tool?: string
    dependsOn?: string[]
    durationMs?: number
    sourceIds?: string[]
    attempts?: number
  }[]
}

export interface HistoryMessage extends ImageDimensions {
  errorCode?: string
  taskPlan?: TaskPlan
  executionId?: string
  id: number
  turnId: number
  is_user: boolean
  content: string
  imageId?: string
  requestId?: string
  status?: TurnStatus
  message?: string
  sources?: string[]
  citations?: DocumentCitation[]
  steps?: ToolStep[]
}

interface HistoryPage extends ApiResult {
  nextAfter: string | null
  targetMessageId?: number
  historyVersion: string
  changed?: HistoryMessage[]
  changesOverflow?: boolean
  history: HistoryMessage[]
  nextBefore: string | null
  total: number
  totalPages: number
}

export interface ChatRequest {
  question: string
  executionId: string
  modelType: 'auto'
  requestId: string
  sessionId?: string
  imageId?: string
  retry?: boolean
  documentScope?: DocumentScopeRequest
}

export interface ChatProgressState {
  taskPlan?: TaskPlan
  executionId?: string
  requestId: string
  stepId: string
  type: string
  status: 'running'
  message: string
}

export interface ChatResult extends ImageDimensions {
  errorCode?: string
  taskPlan?: TaskPlan
  executionId?: string
  progress?: ChatProgressState
  sessionId: string
  sessionTitle?: string
  sessionCreatedAt?: string
  sessionUpdatedAt?: string
  requestId: string
  userMessageId: number
  replyId?: number
  status: TurnStatus
  question: string
  Information?: string
  imageId?: string
  sources?: string[]
  citations?: DocumentCitation[]
  steps?: ToolStep[]
  message?: string
}

export async function getHistory(sessionId: string, signal: AbortSignal, before?: string,
  refresh?: { since: string; firstTurn: number; lastTurn: number },
  window?: { around: number } | { after: string },
) {
  const { data } = await api.get<HistoryPage>(
    '/AI/chat/sessions/' + encodeURIComponent(sessionId) + '/messages', { signal, params: { before, ...refresh, ...window } },
  )
  checkResult(data, '历史消息加载失败，请重试')
  return data
}

export interface ProgressResult extends ApiResult {
  requestId: string
  executionId: string
  sessionId: string
  userMessageId: number
  status: TurnStatus
  revision: number
  changed: boolean
  statusOnly?: boolean
  stopping?: boolean
  progress?: ChatProgressState
  steps?: ToolStep[]
  taskPlan?: TaskPlan
}

export async function getProgress(id: string, executionId: string, since: number, signal: AbortSignal) {
  const { data } = await api.get<ProgressResult>('/AI/chat/requests/' + encodeURIComponent(id) + '/progress',
    { signal, params: { executionId, since } })
  checkResult(data, '进度暂不可用')
  if (data.requestId !== id || data.executionId !== executionId || !data.sessionId ||
    !data.userMessageId || !Number.isSafeInteger(data.revision) || data.revision < 0 ||
    !['processing', 'completed', 'failed', 'stopped'].includes(data.status)) throw new Error('进度编号无效')
  return data
}

export async function getChatResult(requestId: string, signal: AbortSignal) {
  const response = await api.get<ChatResult>('/AI/chat/requests/' + encodeURIComponent(requestId), {
    signal,
    validateStatus: (status) => status === 200 || status === 404,
  })
  return response.status === 404 ? null : checkAutoResult(response.data, requestId)
}

export async function stopChat(requestId: string, executionId: string, signal: AbortSignal) {
  const response = await api.post<ChatResult>('/AI/chat/requests/' + encodeURIComponent(requestId) + '/stop',
    { executionId }, { signal, validateStatus: (status) => status === 200 || status === 404 })
  return response.status === 404 ? null : checkAutoResult(response.data, requestId)
}

function checkAutoResult(data: Partial<ChatResult> & { status_msg?: string }, requestId: string): ChatResult {
  if (data.requestId === requestId && data.sessionId && data.userMessageId && data.status) {
    return data as ChatResult
  }
  throw Object.assign(new Error(data.status_msg || '发送失败，请检查发送结果'), { errorCode: data.errorCode })
}

export async function sendChat(request: ChatRequest, signal: AbortSignal) {
  const { data } = await api.post<ChatResult>('/AI/chat/auto', request, {
    signal,
    validateStatus: (status) => status === 200 || status === 202 || status === 502,
  })
  return checkAutoResult(data, request.requestId)
}

export async function sendStreamingChat(
  request: ChatRequest, signal: AbortSignal, onEvent: ChatStreamHandler,
) {
  const token = getToken()
  const authorization = token ? 'Bearer ' + token : undefined
  const response = await fetch('/api/AI/chat/auto/stream', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(authorization ? { Authorization: authorization } : {}),
    },
    body: JSON.stringify(request),
    signal,
  })

  if (response.status === 401) handleUnauthorized(authorization)
  const contentType = response.headers.get('content-type') ?? ''
  if (contentType.includes('application/json')) {
    return checkAutoResult(await response.json(), request.requestId)
  }
  if (!response.ok || !response.body || !contentType.includes('text/event-stream')) {
    throw new Error('发送失败，请检查发送结果')
  }
  return readChatStream(response.body, request.requestId, onEvent, request.executionId)
}
