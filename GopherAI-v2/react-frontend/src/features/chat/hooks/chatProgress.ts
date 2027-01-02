import { isAxiosError } from 'axios'
import { getProgress, type ProgressResult } from '../api/chat'
import { acceptSnapshot, intervalMs } from '../utils/progressPolicy'

// One scheduler per ordinary POST. Nothing here owns the answer or resubmits a question.
export function watchProgress(id: string, execution: string, signal: AbortSignal,
  foreground: () => boolean, apply: (value: ProgressResult, changed: boolean) => void, onTerminal?: () => void) {
  let timer: number | undefined
  let since = 0
  let delay = 0
  let busy = false
  let resume = false
  let ended = false
  function schedule(ms: number) {
    clearTimeout(timer)
    if (!signal.aborted && !ended && !document.hidden && navigator.onLine) {
      timer = window.setTimeout(() => void poll(), ms)
    }
  }
  function wake() {
    if (busy) resume = true
    else schedule(0)
  }
  function dispose() {
    if (ended) return
    ended = true
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', wake)
    window.removeEventListener('online', wake)
    window.removeEventListener('offline', wake)
    signal.removeEventListener('abort', dispose)
  }
  async function poll() {
    if (busy || ended || signal.aborted || document.hidden || !navigator.onLine) return
    busy = true
    let changed = false
    try {
      const data = await getProgress(id, execution, since, AbortSignal.any([signal, AbortSignal.timeout(5000)]))
      if (ended || signal.aborted) return
      if (data.status !== 'processing') { dispose(); onTerminal?.(); return }
      changed = acceptSnapshot(since, data)
      apply(data, changed)
      if (changed) since = data.revision
    } catch (error) {
      if (isAxiosError(error) && error.response?.status === 409) { dispose(); onTerminal?.() }
      // A pre-commit 404 or a transient network failure says nothing about the POST.
    } finally {
      busy = false
      delay = intervalMs(delay, changed, foreground())
      schedule(resume ? 0 : delay + Math.floor(Math.random() * 90))
      resume = false
    }
  }
  document.addEventListener('visibilitychange', wake)
  window.addEventListener('online', wake)
  window.addEventListener('offline', wake)
  signal.addEventListener('abort', dispose, { once: true })
  schedule(800)
  return dispose
}
