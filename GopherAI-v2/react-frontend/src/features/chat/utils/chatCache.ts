import type { ChatMessage } from './chatMessages'
import { isDraft } from '../../sessions/useChatSessions'

const inactiveSessionLimit = 10
const inactiveMessageLimit = 100

export interface HistoryPosition {
  id: number
  turnId: number
}

export function comparePositions(left: HistoryPosition, right: HistoryPosition) {
  return left.turnId - right.turnId || left.id - right.id
}

export function historyPosition(message: ChatMessage): HistoryPosition | undefined {
  const id = message.messageId
  if (id !== undefined) return { id, turnId: message.turnId ?? id }
}

export function retainFrom(messages: ChatMessage[], first: HistoryPosition) {
  return messages.filter((message) => {
    const position = historyPosition(message)
    return !position || comparePositions(position, first) >= 0
  })
}

export function planChatCache(
  visited: Map<string, number>,
  activeId: string,
  pendingId: string | null,
  threads: Record<string, ChatMessage[]>,
  history: Record<string, { first?: HistoryPosition }>,
) {
  const inactive = [...new Set([...Object.keys(threads), ...Object.keys(history)])]
    .filter((id) => !isDraft(id) && id !== activeId && id !== pendingId &&
      !threads[id]?.some(({ messageId, pending, status }) =>
        messageId === undefined || pending || status === 'processing' || status === 'unknown' || status === 'unsaved'))
    .sort((left, right) => (visited.get(right) ?? 0) - (visited.get(left) ?? 0))

  const forget = new Set(inactive.slice(inactiveSessionLimit))
  const trim = new Map<string, HistoryPosition>()
  for (const id of inactive.slice(0, inactiveSessionLimit)) {
    const messages = threads[id]
    if (!messages || messages.length <= inactiveMessageLimit) continue
    const first = history[id]?.first
    if (!first) {
      // A local-only thread has no validated history boundary to resume from.
      forget.add(id)
      continue
    }
    const saved = messages.flatMap((message) => {
      const position = historyPosition(message)
      return position && comparePositions(position, first) >= 0 ? [position] : []
    })
    const boundary = saved.length >= inactiveMessageLimit ? saved.at(-inactiveMessageLimit) : undefined
    if (boundary) trim.set(id, boundary)
    else forget.add(id)
  }
  return { forget, trim }
}
