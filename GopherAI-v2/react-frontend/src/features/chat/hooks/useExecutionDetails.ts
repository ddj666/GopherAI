import { useEffect, useRef, useState } from 'react'
import { getExecution, type ExecutionSummary } from '../api/chat'

// Mounted with a request + execution key, within the current account's turn.
// Retain only this panel's result. No global history cache or polling.
export function useExecutionDetails(requestId: string, executionId: string) {
  const [details, setDetails] = useState<ExecutionSummary | 'loading' | 'unavailable' | 'stale' | 'failed'>()
  const active = useRef<AbortController | null>(null)
  useEffect(() => () => active.current?.abort(), [])
  async function load() {
    if (active.current || (details && details !== 'failed')) return
    const controller = new AbortController()
    active.current = controller
    setDetails('loading')
    try {
      const data = await getExecution(requestId, executionId, controller.signal)
      if (!controller.signal.aborted) setDetails(data)
    } catch {
      if (!controller.signal.aborted) setDetails('failed')
    } finally {
      active.current = null
    }
  }
  return { details, load }
}
