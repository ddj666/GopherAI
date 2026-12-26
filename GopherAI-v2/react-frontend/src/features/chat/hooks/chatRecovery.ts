import { getChatResult } from '../api/chat'

const ownerKey = 'gopherai:recovery-owner'
const storageKey = 'gopherai:pending-chat-requests'

export function clearPendingChatRequests() {
  try {
    sessionStorage.removeItem(storageKey)
    sessionStorage.removeItem(ownerKey)
  } catch {
    // Storage may be unavailable.
  }
}

export function scopeRecovery(owner: string) {
  try {
    const previous = sessionStorage.getItem(ownerKey)
    if (previous && previous !== owner) clearPendingChatRequests()
    sessionStorage.setItem(ownerKey, owner)
  } catch {
    // IndexedDB remains scoped by owner.
  }
}

export function rememberedRequests(): string[] {
  try {
    const items: unknown = JSON.parse(sessionStorage.getItem(storageKey) ?? '[]')
    return Array.isArray(items) ? items.filter((id): id is string => typeof id === 'string') : []
  } catch {
    return []
  }
}

export function rememberRequest(requestId: string, pending: boolean) {
  const ids = new Set(rememberedRequests())
  if (pending) ids.add(requestId)
  else ids.delete(requestId)
  try {
    sessionStorage.setItem(storageKey, JSON.stringify([...ids]))
  } catch {
    // The session list still provides recovery when browser storage is unavailable.
  }
}

// 恢复只读原请求。网络恢复时提前结束等待，不自动重发问题。
export function waitForNetwork(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    const timer = window.setTimeout(finish, ms)
    function finish() {
      window.clearTimeout(timer)
      window.removeEventListener('online', finish)
      signal.removeEventListener('abort', finish)
      resolve()
    }
    window.addEventListener('online', finish)
    signal.addEventListener('abort', finish)
  })
}

export async function recoverResult(id: string, signal: AbortSignal) {
  const delays = [0, 800, 1600, 3200]
  for (const [index, delay] of delays.entries()) {
    const last = index === delays.length - 1
    signal.throwIfAborted()
    if (delay) await waitForNetwork(delay, signal)
    signal.throwIfAborted()
    try {
      const result = await getChatResult(id, AbortSignal.any([signal, AbortSignal.timeout(4000)]))
      if (result && result.status !== 'processing') return result
      if (last) return result
    } catch (error) {
      if (signal.aborted || last) throw error
    }
  }
  throw new Error('发送结果待确认')
}
