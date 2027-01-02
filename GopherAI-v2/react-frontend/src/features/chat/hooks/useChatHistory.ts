import { useCallback, useEffect, useRef, useState } from 'react'
import { isAxiosError } from 'axios'
import { refreshFailure, type SyncResult } from '../utils/refreshTiming'
import { getHistory } from '../api/chat'
import { apiErrorMessage } from '../../../shared/api/client'
import { fromHistory, mergeHistory, type ChatMessage } from '../utils/chatMessages'
import { comparePositions, type HistoryPosition } from '../utils/chatCache'
import { isDraft } from '../../sessions/useChatSessions'

function failureResult(error: unknown): SyncResult {
  if (!isAxiosError(error)) return { kind: 'permanent' }
  return refreshFailure(error.response?.status, error.response?.data?.errorCode ?? (error.response ? undefined : error.code))
}

interface HistoryState {
  retryOnConnect?: boolean
  first?: HistoryPosition
  last?: HistoryPosition
  historyVersion?: string
  initialized?: boolean
  latestLoadedAt?: number
  nextBefore?: string | null
  loading?: boolean
  loadingOlder?: boolean
  error?: string
  olderError?: string
  pages?: number
  totalPages?: number
  syncVersion?: number
  prependVersion?: number
}

interface HistoryRequest {
  controller: AbortController
  older: boolean
  version: number
  /** 自动同步的刷新请求：不算「同步中」，也不阻塞发送。 */
  refresh?: boolean
}

export interface HistoryUpdate {
  sessionId: string
  messages: ChatMessage[]
  older: boolean
  startedAt: number
  auto?: boolean
}

export function useChatHistory(
  activeId: string,
  readMessageVersion: () => number,
  writeHistory: (page: HistoryUpdate) => void,
  messages: ChatMessage[],
  browsingSessionId?: string,
) {
  const [states, setStates] = useState<Record<string, HistoryState>>({})
  const inFlight = useRef(new Map<string, HistoryRequest>())
  const sequence = useRef(0)

  useEffect(() => {
    const requests = inFlight.current
    return () => {
      requests.forEach(({ controller }) => controller.abort())
      requests.clear()
    }
  }, [])

  const load = useCallback(async (sessionId: string, before?: string, beforePrepend?: () => void) => {
    const requests = inFlight.current
    const older = before !== undefined
    const previous = requests.get(sessionId)
    if (older && previous && !previous.refresh) return false
    previous?.controller.abort()
    const controller = new AbortController()
    const request = { controller, older, version: ++sequence.current }
    requests.set(sessionId, request)
    const startedAt = readMessageVersion()
    const isCurrent = () => requests.get(sessionId) === request && !controller.signal.aborted

    setStates((state) => ({
      ...state,
      [sessionId]: {
        ...state[sessionId],
        loading: !older,
        loadingOlder: older,
        error: older ? state[sessionId]?.error : undefined,
        olderError: undefined,
      },
    }))

    try {
      const page = await getHistory(sessionId, controller.signal, before)
      if (!isCurrent()) return false
      if (older) beforePrepend?.()
      const receivedAt = Date.now()
      writeHistory({ sessionId, messages: page.history.map(fromHistory), older, startedAt })
      setStates((state) => ({
        ...state,
        [sessionId]: {
          initialized: true,
          latestLoadedAt: older ? state[sessionId]?.latestLoadedAt : receivedAt,
          first: page.history[0] ?? (older ? state[sessionId]?.first : undefined),
          last: older ? state[sessionId]?.last : page.history.at(-1),
          historyVersion: older ? state[sessionId]?.historyVersion : page.historyVersion,
          nextBefore: page.nextBefore,
          pages: older ? (state[sessionId]?.pages ?? 1) + 1 : 1,
          // 翻页响应不再带总数，沿用第一页的页码。
          totalPages: page.totalPages || state[sessionId]?.totalPages,
          syncVersion: older ? state[sessionId]?.syncVersion : request.version,
          prependVersion: older ? request.version : undefined,
        },
      }))
      return true
    } catch (failure) {
      if (isCurrent()) {
        const error = apiErrorMessage(failure, older ? '更早消息加载失败，请重试' : '历史消息加载失败，请重试')
        setStates((state) => ({
          ...state,
          [sessionId]: {
            ...state[sessionId],
            retryOnConnect: !older && failureResult(failure).kind === 'transient',
            loading: false,
            loadingOlder: false,
            error: older ? state[sessionId]?.error : error,
            olderError: older ? error : undefined,
          },
        }))
      }
      return false
    } finally {
      if (isCurrent()) requests.delete(sessionId)
    }
  }, [readMessageVersion, writeHistory])

  const history = states[activeId]
  useEffect(() => {
    if (browsingSessionId !== activeId && !isDraft(activeId) && !history?.initialized && !history?.error && !inFlight.current.has(activeId)) {
      void load(activeId)
    }
  }, [activeId, browsingSessionId, history?.initialized, history?.error, load])

  // Initial loads have no version to check and do not enter the refresh scheduler.
  useEffect(() => {
    if (!history?.retryOnConnect || history.initialized || browsingSessionId === activeId) return
    let pending = false
    const recover = () => {
      if (pending && !document.hidden && navigator.onLine && !inFlight.current.has(activeId)) {
        pending = false
        void load(activeId)
      }
    }
    const onOnline = () => {
      pending = true
      recover()
    }
    window.addEventListener('online', onOnline)
    document.addEventListener('visibilitychange', recover)
    return () => {
      window.removeEventListener('online', onOnline)
      document.removeEventListener('visibilitychange', recover)
    }
  }, [activeId, browsingSessionId, history?.retryOnConnect, history?.initialized, load])

  const markNewSession = useCallback((sessionId: string) => {
    setStates((state) => state[sessionId] ? state : {
      ...state, [sessionId]: { initialized: true, nextBefore: null },
    })
  }, [])

  const refreshLatest = async (sessionId: string, shouldApply: () => boolean, signal: AbortSignal): Promise<SyncResult> => {
    const requests = inFlight.current
    const cached = states[sessionId]
    if (requests.has(sessionId) || !cached?.initialized) return { kind: 'deferred' }
    const controller = new AbortController()
    const cancel = () => controller.abort()
    signal.addEventListener('abort', cancel, { once: true })
    const request = { controller, older: false, version: ++sequence.current, refresh: true }
    requests.set(sessionId, request)
    const startedAt = readMessageVersion()
    const isCurrent = () => requests.get(sessionId) === request && !controller.signal.aborted

    try {
      const { first, last, historyVersion } = cached
      const refresh = first && last && historyVersion !== undefined
        ? { since: historyVersion, firstTurn: first.turnId, lastTurn: last.turnId }
        : undefined
      const latest = await getHistory(sessionId, controller.signal, undefined, refresh)
      if (!isCurrent()) return { kind: 'cancelled' }
      if ('unchanged' in latest) return { kind: 'success', newer: false }
      const changed = latest.historyVersion !== historyVersion
      if (!changed || !shouldApply()) return { kind: 'success', newer: changed }

      const savedIds = new Set<number>()
      if (first && last) {
        for (const message of messages) {
          if (message.messageId === undefined) continue
          const row = { id: message.messageId, turnId: message.turnId ?? message.messageId }
          if (comparePositions(row, first) >= 0 && comparePositions(row, last) <= 0) savedIds.add(row.id)
        }
      }

      let page = latest
      let incoming = [...latest.history]
      let overlaps = incoming.some(({ id }) => savedIds.has(id))
      for (let pages = 1; !overlaps && page.nextBefore && savedIds.size && !latest.changesOverflow && pages < 3; pages++) {
        page = await getHistory(sessionId, controller.signal, page.nextBefore)
        if (!isCurrent()) return { kind: 'cancelled' }
        if (page.historyVersion !== latest.historyVersion) return { kind: 'deferred' }
        incoming = [...page.history, ...incoming]
        overlaps = page.history.some(({ id }) => savedIds.has(id))
      }
      if (!shouldApply()) return { kind: 'success', newer: true }

      const merge = overlaps && !latest.changesOverflow
      const earliest = incoming[0]
      const keepCursor = merge && first && earliest && comparePositions(first, earliest) <= 0
      const nextBefore = merge ? (keepCursor ? cached.nextBefore : page.nextBefore) : latest.nextBefore
      const mergedFirst = merge ? (keepCursor ? first : earliest) : latest.history[0]
      const updates = (merge ? [...incoming, ...(latest.changed ?? [])] : latest.history).map(fromHistory)
      // Count actual surviving rows, including replacements that remove a stopped reply.
      const count = merge
        ? mergeHistory(messages.filter(m => m.messageId !== undefined && savedIds.has(m.messageId)),
          updates, true, startedAt, true).length
        : latest.history.length
      writeHistory({ sessionId, older: merge, startedAt, auto: true, messages: updates })
      setStates((state) => ({
        ...state,
        [sessionId]: {
          ...state[sessionId], initialized: true, nextBefore,
          first: mergedFirst, last: latest.history.at(-1), historyVersion: latest.historyVersion,
          pages: Math.ceil(count / 50), totalPages: latest.totalPages,
        },
      }))
      return { kind: 'success', newer: false }
    } catch (failure) {
      return isCurrent() ? failureResult(failure) : { kind: 'cancelled' }
    } finally {
      signal.removeEventListener('abort', cancel)
      if (requests.get(sessionId) === request) requests.delete(sessionId)
    }
  }

  const isSyncing = useCallback((sessionId: string) => {
    const request = inFlight.current.get(sessionId)
    return request !== undefined && !request.older && !request.refresh
  }, [])

  const pruneHistory = useCallback((forget: Set<string>, trim: Map<string, HistoryPosition>) => {
    const requests = inFlight.current
    for (const id of forget) {
      requests.get(id)?.controller.abort()
      requests.delete(id)
    }
    // A late refresh based on the pre-trim boundary must not replace the new cursor.
    for (const id of trim.keys()) {
      requests.get(id)?.controller.abort()
      requests.delete(id)
    }
    setStates((state) => {
      const next = { ...state }
      for (const id of forget) delete next[id]
      for (const [id, first] of trim) {
        if (!next[id]) continue
        next[id] = {
          ...next[id], first, nextBefore: first.turnId + ':' + first.id,
          pages: 2, loading: false, loadingOlder: false, olderError: undefined,
        }
      }
      return next
    })
  }, [])

  return {
    history, cacheStates: states, pruneHistory, markNewSession, isSyncing, sync: load, refreshLatest,
    loadOlder: (beforePrepend: () => void) => {
      if (history?.nextBefore) return load(activeId, history.nextBefore, beforePrepend)
    },
  }
}
