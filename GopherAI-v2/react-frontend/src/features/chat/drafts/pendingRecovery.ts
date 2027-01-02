import { ttl, type Pending } from './schema.ts'

export interface RecoveryMetadata {
  firstObservedAt: number
  missingSince?: number
  confirmedMissingCount: number
  nextCheckAt: number
  pausedAt?: number
}

export function classifyPending(item: Pending | undefined, revision?: string) {
  if (item?.accepted) return 'processing'
  if (item?.draftRevision && item.draftRevision === revision && !item.recovery) return 'recoverable'
  return 'queryOnly'
}

export function recoveryDelay(meta: RecoveryMetadata | undefined, now: number) {
  if (!meta) return 0
  if (meta.pausedAt !== undefined) return Infinity
  return Math.max(0, meta.nextCheckAt - now)
}

// One successful request_not_found per window. A transport error breaks the sequence.
// Manual checks can discover a real answer but cannot accelerate expiry or restart a paused timer.
export function observeRecovery(previous: RecoveryMetadata | undefined, missing: boolean, now: number): RecoveryMetadata {
  const firstObservedAt = previous?.firstObservedAt ?? now
  if (previous?.pausedAt !== undefined) return previous
  if (!missing) return { firstObservedAt, confirmedMissingCount: 0, nextCheckAt: now + 30_000 }
  if (previous && now < previous.nextCheckAt) return previous
  const missingSince = previous?.missingSince ?? now
  const count = (previous?.confirmedMissingCount ?? 0) + 1
  return {
    firstObservedAt, missingSince, confirmedMissingCount: count,
    nextCheckAt: missingSince + (count === 1 ? 30_000 : 120_000),
    pausedAt: count >= 3 ? now : undefined,
  }
}

export function expiredRecovery(meta: RecoveryMetadata, now: number) {
  return now - meta.firstObservedAt >= ttl
}
