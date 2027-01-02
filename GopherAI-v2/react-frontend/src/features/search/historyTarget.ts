export interface HistoryTarget {
  messageId: number
  turnId?: number
  role?: 'user' | 'assistant'
}

// A generic 404 can also mean that the session is no longer accessible.
export function fallbackQuestion(target: HistoryTarget, status?: number, code?: string) {
  const id = target.turnId
  if (status === 404 && code === 'history_target_not_found' && target.role === 'assistant' &&
      id !== undefined && Number.isSafeInteger(id) && id > 0 && id < target.messageId) return id
}

export function windowAction(version: string, check: {
  historyVersion: string
  changesOverflow?: boolean
  changed?: unknown[] | null
}) {
  if (check.historyVersion !== version) return 'retry'
  return check.changesOverflow || check.changed?.length ? 'relocate' : 'merge'
}
