import type { ChatResult } from '../api/chat'

type ReadResult = () => Promise<ChatResult | null>

// Submit the stop once. Its response can be lost even if it committed.
export async function confirmStop(
  executionId: string, submit: ReadResult, check: ReadResult, signal: AbortSignal,
  wait: (delay: number, signal: AbortSignal) => Promise<void>,
) {
  for (const delay of [0, 500, 1000, 1000, 2000, 2000, 2000]) {
    if (signal.aborted) return
    if (delay) await wait(delay, signal)
    if (signal.aborted) return
    try {
      const result = await (delay ? check() : submit())
      if (signal.aborted || (result?.executionId && result.executionId !== executionId)) return
      if (result && result.status !== 'processing') return result
    } catch {
      // A timeout or a transient failure gives no information about the commit.
    }
  }
}
