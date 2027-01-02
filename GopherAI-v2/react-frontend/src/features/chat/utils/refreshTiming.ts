// A successful full read covers the initial activation. A subsequent return
// within the throttle window must still be checked once, at its trailing edge.
export function refreshDelay(now: number, loaded: number | undefined, checked: number | undefined, deferred: boolean) {
  const last = Math.max(loaded ?? -Infinity, checked ?? -Infinity)
  const wait = Math.min(10_000, last + 10_000 - now)
  if (wait <= 0) return 0
  return deferred ? wait : undefined
}

export type SyncResult =
  | { kind: 'success'; newer: boolean }
  | { kind: 'cancelled' | 'permanent' | 'deferred' | 'transient' }

export function refreshFailure(status?: number, code?: string): SyncResult {
  if (code === 'ERR_CANCELED') return { kind: 'cancelled' }
  if (status === undefined || status === 408 || status === 429 || status === 502 ||
      status === 503 || status === 504 || (status === 500 && !code)) return { kind: 'transient' }
  return { kind: 'permanent' }
}

export function retryDelay(failures: number): number | undefined {
  return [1000, 3000, 10000][failures - 1]
}
