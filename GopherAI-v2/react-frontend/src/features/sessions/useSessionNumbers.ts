import { useMemo } from 'react'
import type { ChatSession } from './api/sessions'

/** The server numbers sessions by creation order across all pages. */
export function useSessionNumbers(sessions: ChatSession[]) {
  return useMemo(() => {
    const numbers = new Map(sessions.map(({ sessionId, number }) => [sessionId, number]))
    return {
      code: (sessionId: string) => {
        const value = numbers.get(sessionId)
        return value === undefined ? 'ch-—' : 'ch-' + String(value).padStart(2, '0')
      },
    }
  }, [sessions])
}
