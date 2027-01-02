import { refreshDelay, retryDelay, type SyncResult } from '../utils/refreshTiming'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

interface AutoSyncOptions {
  enabled: boolean
  latestLoadedAt?: number
  sessionId?: string
  busy: boolean
  followsLatest: () => boolean
  cachedMessages: Record<string, unknown>
  refresh: (sessionId: string, apply: () => boolean, signal: AbortSignal) => Promise<SyncResult>
}

type Notice = 'newer' | 'failed' | undefined

export function useAutoSync(options: AutoSyncOptions) {
  const [notices, setNotices] = useState<Record<string, Notice>>({})
  const lastSuccess = useRef(new Map<string, number>())
  const previousSession = useRef<string | undefined>(undefined)
  const latest = useRef(options)
  const resume = useRef<() => void>(undefined)
  const reset = useRef<() => void>(undefined)
  useLayoutEffect(() => { latest.current = options })

  const { sessionId, enabled, busy, latestLoadedAt } = options
  useEffect(() => {
    const switched = previousSession.current !== sessionId
    previousSession.current = sessionId
    if (!enabled || !sessionId) return
    const id = sessionId
    let disposed = false
    let request: AbortController | undefined
    let timer: number | undefined
    let pending = true
    let deferred = switched && !!latest.current.latestLoadedAt
    let failures = 0
    let retryAt = 0
    let reconnect = false
    let offline = !navigator.onLine
    const active = () => !disposed && latest.current.enabled && latest.current.sessionId === id

    function schedule(delay = 0) {
      window.clearTimeout(timer)
      if (pending && active() && !request && !offline && !document.hidden && !latest.current.busy) {
        timer = window.setTimeout(() => void run(), delay)
      }
    }

    async function run() {
      if (!pending || !active() || request || offline || document.hidden || latest.current.busy) return
      const now = Date.now()
      const delay = reconnect ? 0 : failures ? retryAt - now :
        refreshDelay(now, latest.current.latestLoadedAt, lastSuccess.current.get(id), deferred)
      if (delay === undefined) {
        pending = false
        return
      }
      if (delay > 0) return schedule(delay)
      pending = deferred = reconnect = false
      request = new AbortController()
      const result = await latest.current.refresh(id,
        () => active() && !offline && !document.hidden && !latest.current.busy && latest.current.followsLatest(),
        request.signal)
      request = undefined
      if (!active()) return
      if (result.kind === 'success') {
        failures = 0
        lastSuccess.current.set(id, Date.now())
        setNotices(state => {
          const next = Object.fromEntries(Object.entries(state).filter(([key]) =>
            key === id || key in latest.current.cachedMessages))
          next[id] = result.newer ? 'newer' : undefined
          return next
        })
      } else if (result.kind === 'transient' || result.kind === 'deferred') {
        if (offline || reconnect) {
          pending = true
        } else {
          const wait = retryDelay(++failures)
          if (wait === undefined) {
            pending = false
            setNotices(state => ({ ...state, [id]: 'failed' }))
          } else {
            retryAt = Date.now() + wait
            pending = true
          }
        }
      }
      schedule()
    }

    function onReturn() {
      if (document.hidden || failures > 3) return
      pending = deferred = true
      schedule(60)
    }
    function onOffline() {
      offline = pending = true
      request?.abort()
      window.clearTimeout(timer)
    }
    function onOnline() {
      if (!offline && (request || reconnect)) return
      offline = false
      reconnect = pending = true
      failures = 0
      schedule(60)
    }
    reset.current = () => {
      pending = deferred = reconnect = false
      failures = 0
      window.clearTimeout(timer)
    }
    resume.current = schedule
    window.addEventListener('online', onOnline)
    window.addEventListener('offline', onOffline)
    window.addEventListener('focus', onReturn)
    document.addEventListener('visibilitychange', onReturn)
    schedule()
    return () => {
      disposed = true
      request?.abort()
      resume.current = reset.current = undefined
      window.clearTimeout(timer)
      window.removeEventListener('online', onOnline)
      window.removeEventListener('offline', onOffline)
      window.removeEventListener('focus', onReturn)
      document.removeEventListener('visibilitychange', onReturn)
    }
  }, [sessionId, enabled])

  useEffect(() => {
    if (!busy) resume.current?.()
  }, [busy, latestLoadedAt])

  useEffect(() => {
    for (const id of lastSuccess.current.keys()) {
      if (id !== sessionId && !(id in options.cachedMessages)) lastSuccess.current.delete(id)
    }
  }, [sessionId, options.cachedMessages])

  const clearNewer = useCallback((id: string) => {
    if (latest.current.sessionId === id) reset.current?.()
    setNotices(state => ({ ...state, [id]: undefined }))
  }, [])

  const notice = sessionId && notices[sessionId]
  return { newerAvailable: notice === 'newer', syncFailed: notice === 'failed', clearNewer }
}
