import { clearPendingChatRequests } from './chatRecovery'
import { draftStore } from '../drafts/store'
import { useCallback, useSyncExternalStore, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { planChatCache, retainFrom } from '../utils/chatCache'
import type { ChatResult } from '../api/chat'
import { emptyThread, mergeHistory, mergeMessages, replaceTurn, type ChatMessage } from '../utils/chatMessages'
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
  const [storage] = useState(() => draftStore(sessionList.selectCopy))
  const local = useSyncExternalStore(storage.subscribe, storage.snapshot)
  const { restoreInitial } = sessionList
  useEffect(() => {
    const controller = new AbortController()
    void storage.init(controller.signal, restoreInitial)
    const flush = () => { void storage.flush() }
    const hide = () => { if (document.hidden) flush() }
    const changed = (event: StorageEvent) => {
      if ((event.key === 'token' || event.key === null) && !storage.valid()) {
        clearPendingChatRequests()
        storage.logout()
        window.location.replace('/login')
      }
    }
    window.addEventListener('storage', changed)
    window.addEventListener('pagehide', flush)
    window.addEventListener('gopherai:logout', storage.logout)
    document.addEventListener('visibilitychange', hide)
    return () => {
      controller.abort()
      window.removeEventListener('storage', changed)
      window.removeEventListener('pagehide', flush)
      window.removeEventListener('gopherai:logout', storage.logout)
      document.removeEventListener('visibilitychange', hide)
      storage.dispose()
    }
  }, [storage, restoreInitial])
  useLayoutEffect(() => { void storage.flush() }, [storage, activeId])
  useEffect(() => {
    if (!local.ready) return
    let timer: number | undefined
    const check = () => {
      if (document.hidden) return
      clearTimeout(timer)
      timer = window.setTimeout(() => { void storage.reconcile(activeId) }, 60)
    }
    check()
    window.addEventListener('focus', check)
    window.addEventListener('pageshow', check)
    document.addEventListener('visibilitychange', check)
    return () => {
      clearTimeout(timer)
      window.removeEventListener('focus', check)
      window.removeEventListener('pageshow', check)
      document.removeEventListener('visibilitychange', check)
    }
  }, [storage, activeId, local.ready])
  const attachment = local.drafts[activeId]?.attachmentId
  useEffect(() => { void storage.restoreImage(activeId) }, [activeId, attachment, storage])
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

  const { send, retry, checkResult, paused, stop, canStop, stopping, tasks, markRead, unread, sendError, clearError, forgetErrors } = useChatSend({
    activeId, storage, ready: local.ready, isSyncing, bindSession, writeTurn, registerSession,
  })

  useLayoutEffect(() => {
    const { forget, trim } = planChatCache(visited.current, activeId, tasks, threads.messages, cacheStates)
    const mappings = Object.entries(threads.sessionByDraft).filter(([key]) => tasks.has(key))
    const clearMappings = mappings.length < Object.keys(threads.sessionByDraft).length
    if (!forget.size && !trim.size && !clearMappings) return
    for (const id of forget) visited.current.delete(id)
    if (forget.size || trim.size) pruneHistory(forget, trim)
    if (forget.size) forgetErrors(forget)
    setThreads((state) => {
      const messages = { ...state.messages }
      for (const id of forget) delete messages[id]
      for (const [id, first] of trim) messages[id] = retainFrom(messages[id] ?? emptyThread, first)
      return { messages, sessionByDraft: clearMappings ? Object.fromEntries(mappings) : state.sessionByDraft }
    })
  }, [activeId, tasks, threads, cacheStates, pruneHistory, forgetErrors])

  // Avoid listing both the provisional and saved rows while a concurrent first send is binding.
  const { refreshSessions } = sessionList
  const hadTasks = useRef(false)
  useEffect(() => {
    if (tasks.size) hadTasks.current = true
    else if (hadTasks.current) {
      hadTasks.current = false
      void refreshSessions()
    }
  }, [tasks, refreshSessions])

  async function loadHistory(sessionId: string) {
    const ok = await sync(sessionId)
    if (ok) clearError(sessionId)
    return ok
  }

  return {
    ...sessionList, storage, local, tasks, markRead, unread, messages: threads.messages[activeId] ?? emptyThread, cachedMessages: threads.messages,
    history, sendError, clearError, loadHistory, loadOlder, refreshLatest, send, retry, checkResult, paused, stop, canStop, stopping,
  }
}
