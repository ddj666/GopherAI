import { useCallback, useEffect, useRef, useState } from 'react'

interface AutoSyncOptions {
  enabled: boolean
  sessionId?: string
  busy: boolean
  followsLatest: () => boolean
  cachedMessages: Record<string, unknown>
  refresh: (sessionId: string, apply: () => boolean) => Promise<{ ok: boolean; newer?: boolean }>
}

const syncInterval = 10_000

export function useAutoSync(options: AutoSyncOptions) {
  const [newer, setNewer] = useState<Record<string, boolean>>({})
  const lastRun = useRef(new Map<string, number>())
  const deferred = useRef(new Set<string>())
  const running = useRef(new Set<string>())
  const timer = useRef<number | undefined>(undefined)
  const latest = useRef(options)
  useEffect(() => { latest.current = options })

  const run = useCallback(async function check() {
    const { enabled, sessionId, busy, refresh } = latest.current
    if (!enabled || !sessionId || document.visibilityState !== 'visible') return
    if (busy) {
      deferred.current.add(sessionId)
      return
    }
    if (running.current.has(sessionId)) return

    const remaining = syncInterval - (Date.now() - (lastRun.current.get(sessionId) ?? 0))
    if (remaining > 0) {
      if (deferred.current.has(sessionId)) {
        window.clearTimeout(timer.current)
        timer.current = window.setTimeout(() => { void check() }, remaining)
      }
      return
    }
    deferred.current.delete(sessionId)
    running.current.add(sessionId)
    lastRun.current.set(sessionId, Date.now())
    try {
      const result = await refresh(sessionId, () => {
        const current = latest.current
        return current.sessionId === sessionId && !current.busy && current.followsLatest() &&
          document.visibilityState === 'visible'
      })
      if (result.ok) {
        const { cachedMessages, sessionId: active } = latest.current
        setNewer((state) => {
          const next = Object.fromEntries(Object.entries(state).filter(([id]) => id === active || id in cachedMessages))
          if (sessionId === active || sessionId in cachedMessages) next[sessionId] = Boolean(result.newer)
          return next
        })
      }
    } finally {
      running.current.delete(sessionId)
    }
  }, [])

  useEffect(() => {
    const onReturn = () => { void run() }
    window.addEventListener('focus', onReturn)
    document.addEventListener('visibilitychange', onReturn)
    return () => {
      window.removeEventListener('focus', onReturn)
      document.removeEventListener('visibilitychange', onReturn)
      window.clearTimeout(timer.current)
    }
  }, [run])

  useEffect(() => {
    window.clearTimeout(timer.current)
    if (options.enabled && !options.busy) void run()
  }, [options.sessionId, options.enabled, options.busy, run])

  useEffect(() => {
    const hasCache = (id: string) => id === options.sessionId || id in options.cachedMessages
    for (const id of lastRun.current.keys()) {
      if (!hasCache(id)) lastRun.current.delete(id)
    }
    for (const id of deferred.current) {
      if (!hasCache(id)) deferred.current.delete(id)
    }
  }, [options.sessionId, options.cachedMessages])

  const clearNewer = useCallback((sessionId: string) => {
    setNewer((state) => ({ ...state, [sessionId]: false }))
  }, [])

  return { newerAvailable: Boolean(options.sessionId && newer[options.sessionId]), clearNewer }
}
