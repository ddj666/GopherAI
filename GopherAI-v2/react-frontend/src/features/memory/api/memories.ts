import { api, checkResult, type ApiResult } from '../../../shared/api/client'

export type MemoryKind = 'decision' | 'preference' | 'constraint'

export interface MemoryInput {
  key: string
  kind: MemoryKind
  content: string
}

export interface SessionMemory extends MemoryInput {
  id: number
  sourceMessageId?: number
}

function memoriesPath(sessionId: string) {
  return '/AI/chat/sessions/' + encodeURIComponent(sessionId) + '/memories'
}

export async function listMemories(sessionId: string, signal: AbortSignal) {
  const { data } = await api.get<ApiResult & { memories: SessionMemory[] }>(memoriesPath(sessionId), { signal })
  checkResult(data, '无法读取会话记忆')
  return data.memories
}

export async function saveMemory(sessionId: string, memory: MemoryInput, signal: AbortSignal, id?: number) {
  const path = memoriesPath(sessionId)
  const { data } = id === undefined
    ? await api.post<ApiResult & { memory: SessionMemory }>(path, memory, { signal })
    : await api.patch<ApiResult & { memory: SessionMemory }>(path + '/' + id, memory, { signal })
  checkResult(data, '无法保存会话记忆')
  return data.memory
}

export async function deleteMemory(sessionId: string, id: number, signal: AbortSignal) {
  const { data } = await api.delete<ApiResult>(memoriesPath(sessionId) + '/' + id, { signal })
  checkResult(data, '无法删除会话记忆')
}
