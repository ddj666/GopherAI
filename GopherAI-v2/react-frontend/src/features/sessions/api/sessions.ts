import { api, checkResult, type ApiResult } from '../../../shared/api/client'

export interface ChatSession {
  sessionId: string
  name: string
  createdAt: string
  updatedAt: string
  number?: number
}

export interface SessionsPage {
  sessions: ChatSession[]
  nextBefore: string | null
}

export async function getSessions(signal: AbortSignal, before?: string) {
  const { data } = await api.get<ApiResult & SessionsPage>('/AI/chat/sessions', { signal, params: { before } })
  checkResult(data, '会话列表加载失败，请重试')
  return data
}

export async function renameSession(sessionId: string, title: string) {
  const { data } = await api.patch<ApiResult & { session?: ChatSession }>(
    '/AI/chat/sessions/' + encodeURIComponent(sessionId), { title },
  )
  checkResult(data, '重命名失败，请重试')
  return data.session
}
