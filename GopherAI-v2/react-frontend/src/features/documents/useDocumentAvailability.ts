import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { listDocuments } from './api/documents'
import { watchLibrary, type Availability } from './documentAvailability'

export function useDocumentAvailability(owner: string | undefined) {
  const [snapshot, setSnapshot] = useState<{ owner: string; state: Availability }>()
  const watch = useRef<ReturnType<typeof watchLibrary> | null>(null)
  const bus = useRef<BroadcastChannel | null>(null)
  useEffect(() => {
    if (owner === undefined) return
    const library = watchLibrary(listDocuments, state => setSnapshot({ owner, state }))
    watch.current = library
    if (owner) {
      try {
        const channel = new BroadcastChannel('gopherai:library:' + owner)
        channel.onmessage = library.changed
        bus.current = channel
      } catch { /* Activation and explicit checks still work. */ }
    }
    const activate = () => { if (!document.hidden) library.activate() }
    window.addEventListener('focus', activate)
    window.addEventListener('online', library.changed)
    document.addEventListener('visibilitychange', activate)
    void library.refresh()
    return () => {
      library.dispose()
      watch.current = null
      bus.current?.close()
      bus.current = null
      window.removeEventListener('focus', activate)
      window.removeEventListener('online', library.changed)
      document.removeEventListener('visibilitychange', activate)
    }
  }, [owner])

  const refreshDocuments = useCallback(() => watch.current?.changed(), [])
  const ensure = useCallback((id: string) => watch.current?.ensure(id), [])
  const updateDocuments = useCallback(() => {
    refreshDocuments()
    bus.current?.postMessage('changed')
  }, [refreshDocuments])

  const state = snapshot && snapshot.owner === owner ? snapshot.state : undefined
  const references = useMemo(() => ({ deleted: state?.deleted, ensure, refreshDocuments }), [state, ensure, refreshDocuments])
  return { documents: state, references, updateDocuments, refreshDocuments }
}

export type ReferenceChecks = ReturnType<typeof useDocumentAvailability>['references']
