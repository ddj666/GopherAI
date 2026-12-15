import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { planChatCache, retainFrom } from '../utils/chatCache'
import type { ChatResult } from '../api/chat'
import { emptyThread, mergeHistory, mergeMessages, replaceTurn, turnMessages, type ChatMessage } from '../utils/chatMessages'
import { useChatHistory, type HistoryUpdate } from './useChatHistory'
import { useChatSend } from './useChatSend'
import { isDraft, useChatSessions } from '../../sessions/useChatSessions'

interface Threads {
  messages: Record<string, ChatMessage[]>
  sessionByDraft: Record<string, string>
}

export function useChat(browsingSessionId?: string) {
  const sessionList = useChatSessions()
  const { activeId, registerSession } = sessionList
  const [threads, setThreads] = useState<Threads>({ messages: {}, sessionByDraft: {} })
  const visited = useRef(new Map<string, number>())
  const visitSequence = useRef(0)
  const sendVersion = useRef(0)

  useLayoutEffect(() => {
    if (!isDraft(activeId)) visited.current.set(activeId, ++visitSequence.current)
  }, [activeId])
  const readMessageVersion = useCallback(() => sendVersion.current, [])

  const writeHistory = useCallback(({ sessionId, messages, older, startedAt, auto }: HistoryUpdate) => {
    setThreads((state) => ({
      ...state,
      messages: {
        ...state.messages,
        [sessionId]: mergeHistory(state.messages[sessionId] ?? emptyThread, messages, older, startedAt, auto),
      },
    }))
  }, [])
  const { history, cacheStates, pruneHistory, markNewSession, isSyncing, sync, loadOlder, refreshLatest } =
    useChatHistory(activeId, readMessageVersion, writeHistory, threads.messages[activeId] ?? emptyThread, browsingSessionId)


  const bindSession = useCallback((origin: string, result: ChatResult) => {
    const { sessionId } = result
    const draft = isDraft(origin) ? origin : undefined
    if (draft) {
      markNewSession(sessionId)
      setThreads((state) => {
        if (state.sessionByDraft[draft] === sessionId) return state
        const { [draft]: local, ...messages } = state.messages
        return {
          sessionByDraft: { ...state.sessionByDraft, [draft]: sessionId },
          messages: { ...messages, [sessionId]: mergeMessages(messages[sessionId] ?? emptyThread, local ?? emptyThread) },
        }
      })
    }
    registerSession(result, draft)
  }, [markNewSession, registerSession])

  const writeTurn = useCallback((origin: string, requestId: string, messages: ChatMessage[]) => {
    const version = ++sendVersion.current
    const update = messages.map((message) => ({ ...message, sendVersion: version }))
    setThreads((state) => {
      const sessionId = state.sessionByDraft[origin] ?? origin
      return {
        ...state,
        messages: {
          ...state.messages,
          [sessionId]: replaceTurn(state.messages[sessionId] ?? emptyThread, requestId, update),
        },
      }
    })
  }, [])

  const restoreTurn = useCallback((result: ChatResult, open: boolean) => {
    registerSession(result, undefined, open)
    writeTurn(result.sessionId, result.requestId, turnMessages(result, true))
  }, [registerSession, writeTurn])

  const { send, retry, stop, canStop, stopping, pendingId, sendError, clearError, forgetErrors } = useChatSend({
    activeId, isSyncing, bindSession, writeTurn, restoreTurn,
  })

  useLayoutEffect(() => {
    const { forget, trim } = planChatCache(visited.current, activeId, pendingId, threads.messages, cacheStates)
    const clearMappings = pendingId === null && Object.keys(threads.sessionByDraft).length > 0
    if (!forget.size && !trim.size && !clearMappings) return
    for (const id of forget) visited.current.delete(id)
    if (forget.size || trim.size) pruneHistory(forget, trim)
    if (forget.size) forgetErrors(forget)
    setThreads((state) => {
      const messages = { ...state.messages }
      for (const id of forget) delete messages[id]
      for (const [id, first] of trim) messages[id] = retainFrom(messages[id] ?? emptyThread, first)
      return { messages, sessionByDraft: clearMappings ? {} : state.sessionByDraft }
    })
  }, [activeId, pendingId, threads, cacheStates, pruneHistory, forgetErrors])

  async function loadHistory(sessionId: string) {
    const ok = await sync(sessionId)
    if (ok) clearError(sessionId)
    return ok
  }

  return {
    ...sessionList, pendingId, messages: threads.messages[activeId] ?? emptyThread, cachedMessages: threads.messages,
    history, sendError, clearError, loadHistory, loadOlder, refreshLatest, send, retry, stop, canStop, stopping,
  }
}
