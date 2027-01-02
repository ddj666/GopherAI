import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react'
import { getDocumentScope, type DocumentScope } from './api/documents'
import { matchesSnapshot, type DraftScopeSnapshot } from './scopeSnapshot'

interface Choice { id: string; scope?: DocumentScope; error?: boolean }

export function useDocumentScope(sessionId: string | undefined, editing: boolean, snapshot?: DraftScopeSnapshot, available?: ReadonlySet<string> | null) {
  const [choice, setChoice] = useState<Choice>()
  if (choice && choice.id !== sessionId) setChoice(undefined)
  const pending = useRef<AbortController | null>(null)
  const refreshCurrent = useRef<(() => void) | null>(null)
  const bus = useRef<BroadcastChannel | null>(null)
  const onRead = useEffectEvent((id: string, next: DocumentScope) => {
    if (id !== sessionId) return
    setChoice({ id, scope: next })
  })

  useEffect(() => {
    if (!sessionId) return
    const id = sessionId
    function refresh() {
      pending.current?.abort()
      const ctrl = new AbortController()
      pending.current = ctrl
      void getDocumentScope(id, ctrl.signal).then(scope => {
        if (!ctrl.signal.aborted) onRead(id, scope)
      }).catch(() => {
        if (!ctrl.signal.aborted) setChoice(prev => prev?.id === id && prev.scope ? prev : { id, error: true })
      })
    }
    function visible() { if (!document.hidden) refresh() }
    refreshCurrent.current = refresh
    refresh()
    try {
      const channel = new BroadcastChannel('gopherai:scope:' + id)
      channel.onmessage = refresh
      bus.current = channel
    } catch { /* Focus refresh and the transaction check remain available. */ }
    window.addEventListener('focus', visible)
    document.addEventListener('visibilitychange', visible)
    return () => {
      pending.current?.abort()
      refreshCurrent.current = null
      bus.current?.close()
      bus.current = null
      window.removeEventListener('focus', visible)
      document.removeEventListener('visibilitychange', visible)
    }
  }, [sessionId])

  const saved = useCallback((scope: DocumentScope) => {
    if (!sessionId) return
    pending.current?.abort()
    setChoice({ id: sessionId, scope })
    bus.current?.postMessage('changed')
  }, [sessionId])

  const current = choice?.id === sessionId ? choice : undefined
  const checkAvailability = useEffectEvent((ids: ReadonlySet<string>) => {
    if (current?.scope?.documents.some(doc => doc.available && !ids.has(doc.id))) {
      refreshCurrent.current?.()
    }
  })
  useEffect(() => {
    if (available) checkAvailability(available)
  }, [available])
  const stale = !!(sessionId && editing && current?.scope && !matchesSnapshot(snapshot, sessionId, current.scope))
  return { ...current, saved, stale, blocked: !!sessionId && (!current?.scope || stale) }
}
