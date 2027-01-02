import { api, checkResult, type ApiResult } from '../../../shared/api/client'

export interface ChatSearchItem {
  sessionId: string
  sessionTitle: string
  sessionCreatedAt: string
  sessionUpdatedAt: string
  messageId?: number
  turnId?: number
  role?: 'user' | 'assistant'
  snippet: string
  createdAt: string
}

export async function searchChatHistory(q: string, signal: AbortSignal, before?: string) {
  const { data } = await api.get<ApiResult & { items: ChatSearchItem[]; nextBefore: string | null }>(
    '/AI/chat/search', { signal, params: { q, before } },
  )
  checkResult(data, '搜索聊天记录失败，请重试')
  return data
}
