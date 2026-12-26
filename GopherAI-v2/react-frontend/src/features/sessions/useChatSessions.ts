import { useCallback, useEffect, useRef, useState } from 'react'
import { getSessions, renameSession as renameSessionRequest, type ChatSession, type SessionsPage } from './api/sessions'
import type { ChatResult } from '../chat/api/chat'
import { apiErrorMessage } from '../../shared/api/client'

const newDraftId = () => 'draft:' + crypto.randomUUID()

interface SessionList extends SessionsPage {
  boundary?: ChatSession
  confirmedUpdatedAt: Map<string, string>
}

export { isDraft } from '../chat/utils/sessionKey'

function compareSessions(a: ChatSession, b: ChatSession) {
  const milliseconds = Date.parse(b.updatedAt) - Date.parse(a.updatedAt)
  if (milliseconds) return milliseconds
  const fraction = (value: string) => (value.match(/\.(\d+)/)?.[1] ?? '').padEnd(9, '0')
  const finer = fraction(b.updatedAt).localeCompare(fraction(a.updatedAt))
  return finer || b.sessionId.localeCompare(a.sessionId)
}

function mergeSessions(previous: ChatSession[], incoming: ChatSession[]) {
  const items = new Map(previous.map((item) => [item.sessionId, item]))
  for (const item of incoming) items.set(item.sessionId, item)
  return [...items.values()].sort(compareSessions)
}

function mergeHead(current: SessionList, page: SessionsPage): SessionList {
  const boundary = page.sessions.at(-1)
  // A moved session only proves continuity when its server sort key is unchanged.
  const overlaps = page.sessions.some(({ sessionId, updatedAt }) =>
    current.confirmedUpdatedAt.get(sessionId) === updatedAt)
  const preserveTail = Boolean(page.nextBefore && overlaps && boundary && current.boundary &&
    compareSessions(boundary, current.boundary) <= 0)
  const retained = preserveTail ? current.sessions : current.sessions.filter((item) =>
    !item.number && (!boundary || compareSessions(item, boundary) < 0))
  return {
    sessions: mergeSessions(retained, page.sessions),
    confirmedUpdatedAt: recordPositions(page.sessions, preserveTail ? current.confirmedUpdatedAt : undefined),
    boundary: preserveTail ? current.boundary : boundary,
    nextBefore: preserveTail ? current.nextBefore : page.nextBefore,
  }
}

function recordPositions(sessions: ChatSession[], previous?: Map<string, string>) {
  const positions = new Map(previous)
  for (const { sessionId, updatedAt } of sessions) positions.set(sessionId, updatedAt)
  return positions
}

export function useChatSessions() {
  const [firstDraft] = useState(newDraftId)
  const [list, setList] = useState<SessionList>(() => ({ sessions: [], nextBefore: null, confirmedUpdatedAt: new Map() }))
  const [active, setActive] = useState<{ id: string; fallback?: ChatSession }>({ id: firstDraft })
  const [loadingSessions, setLoadingSessions] = useState(true)
  const [loadingMoreSessions, setLoadingMoreSessions] = useState(false)
  const [refreshingSessions, setRefreshingSessions] = useState(false)
  const [sessionError, setSessionError] = useState('')
  const head = useRef<AbortController | null>(null)
  const tail = useRef<AbortController | null>(null)

  const loadHead = useCallback(() => {
    head.current?.abort()
    tail.current?.abort()
    tail.current = null
    const controller = new AbortController()
    head.current = controller
    return getSessions(controller.signal).then((page) => {
      if (!controller.signal.aborted) {
        setList((state) => mergeHead(state, page))
        setSessionError('')
      }
    }).catch((failure: unknown) => {
      if (!controller.signal.aborted) setSessionError(apiErrorMessage(failure, '会话列表加载失败，请重试'))
    }).finally(() => {
      if (head.current === controller && !controller.signal.aborted) {
        head.current = null
        setLoadingSessions(false)
        setLoadingMoreSessions(false)
        setRefreshingSessions(false)
      }
    })
  }, [])

  const refreshSessions = useCallback((initial = false) => {
    if (initial) setLoadingSessions(true)
    setRefreshingSessions(true)
    setLoadingMoreSessions(false)
    setSessionError('')
    return loadHead()
  }, [loadHead])

  useEffect(() => {
    void loadHead()
    return () => {
      head.current?.abort()
      tail.current?.abort()
    }
  }, [loadHead])

  async function loadMoreSessions() {
    if (!list.nextBefore || tail.current || head.current) return
    const controller = new AbortController()
    tail.current = controller
    setLoadingMoreSessions(true)
    setSessionError('')
    try {
      const page = await getSessions(controller.signal, list.nextBefore)
      if (!controller.signal.aborted) {
        setList((state) => ({
          sessions: mergeSessions(state.sessions, page.sessions),
          confirmedUpdatedAt: recordPositions(page.sessions, state.confirmedUpdatedAt),
          boundary: page.sessions.at(-1) ?? state.boundary,
          nextBefore: page.nextBefore,
        }))
      }
    } catch (failure) {
      if (!controller.signal.aborted) setSessionError(apiErrorMessage(failure, '更早会话加载失败，请重试'))
    } finally {
      if (tail.current === controller && !controller.signal.aborted) {
        tail.current = null
        setLoadingMoreSessions(false)
      }
    }
  }

  const selectCopy = useCallback((origin: string, id: string) => {
    setActive(current => current.id === origin ? { id } : current)
  }, [])

  const restoreInitial = useCallback((id: string) => {
    setActive(selected => selected.id === firstDraft ? { id } : selected)
  }, [firstDraft])

  function newSession() {
    setActive({ id: newDraftId() })
  }

  const registerSession = useCallback((result: ChatResult, draftId?: string, openRecovered = false) => {
    const { sessionId, sessionTitle, question, sessionCreatedAt, sessionUpdatedAt } = result
    const provisional: ChatSession = {
      sessionId,
      name: (sessionTitle || question).trim().slice(0, 100) || '未命名会话',
      createdAt: sessionCreatedAt || new Date().toISOString(),
      updatedAt: sessionUpdatedAt || new Date().toISOString(),
    }
    setList((state) => {
      const saved = state.sessions.find((item) => item.sessionId === sessionId)
      const item = saved
        ? { ...saved, updatedAt: compareSessions(saved, provisional) < 0 ? saved.updatedAt : provisional.updatedAt }
        : provisional
      return { ...state, sessions: mergeSessions(state.sessions, [item]) }
    })
    if (draftId || openRecovered) {
      setActive((selected) => selected.id === (draftId ?? firstDraft)
        ? { id: sessionId, fallback: provisional } : selected)
    }
  }, [firstDraft])

  async function renameSession(sessionId: string, title: string) {
    const renamed = await renameSessionRequest(sessionId, title)
    setList((state) => ({ ...state, sessions: state.sessions.map((item) =>
      item.sessionId === sessionId ? { ...item, name: renamed?.name ?? title } : item) }))
    setActive((selected) => selected.id === sessionId && selected.fallback
      ? { ...selected, fallback: { ...selected.fallback, name: renamed?.name ?? title } } : selected)
    void refreshSessions()
  }

  return {
    sessions: list.sessions, activeId: active.id,
    activeSession: list.sessions.find(({ sessionId }) => sessionId === active.id) ?? active.fallback,
    loadingSessions, loadingMoreSessions, refreshingSessions, hasMoreSessions: Boolean(list.nextBefore), sessionError,
    newSession, selectCopy, restoreInitial, refreshSessions, loadMoreSessions, registerSession, renameSession,
    openSession: (sessionId: string, fallback?: ChatSession) => {
      setActive({ id: sessionId, fallback: list.sessions.find((item) => item.sessionId === sessionId) ?? fallback })
    },
  }
}
