import { canAdoptSubmission, sameDeliveryIdentity, sameDeliveryScope, sameSubmission } from './sendIdentity.ts'
import { read, transaction, ttl, type Pending, type Stored } from './schema.ts'

export const renewInterval = 10_000
const duration = 30_000
export interface SendClaim {
  requestId: string
  executionId: string
  draftRevision: string
  claimId: string
  holderId: string
  phase: 'preparing' | 'submitted'
  submittedAt?: number
  createdAt: number
  expiresAt: number
}

export function ownsPreparation(current: SendClaim | undefined, expected: SendClaim, now: number) {
  return current?.phase === 'preparing' && current.claimId === expected.claimId &&
    current.holderId === expected.holderId && current.draftRevision === expected.draftRevision &&
    current.executionId === expected.executionId && current.requestId === expected.requestId && current.expiresAt > now
}

// Do not let a second tab's early 404 free a request still travelling to Go.
export function confirmationDelay(item: Pending, now: number) {
  if (item.submittedAt === undefined) return 0
  return Math.max(0, Math.min(duration, item.submittedAt + duration - now))
}

export function claimDraftSend(db: IDBDatabase, owner: string, item: Pending, holderId: string) {
  return transaction(db, ['drafts', 'pendingRequests'], 'readwrite', async tx => {
    const store = tx.objectStore('drafts')
    const row: Stored | undefined = await read(store.get([owner, item.sessionKey]))
    if (!row || !item.draftRevision || row.revision !== item.draftRevision) return { kind: 'conflict' } as const
    const now = Date.now()
    const prior = row.sendClaim
    // A submitted request must be reconciled with the server even after a tab closes.
    if (prior && (prior.phase === 'submitted' || prior.expiresAt > now)) {
      if (prior.phase === 'submitted') {
        const pending: Pending | undefined = await read(tx.objectStore('pendingRequests').get([owner, prior.requestId]))
        return { kind: 'submitted', claim: prior, pending } as const
      }
      return { kind: 'preparing', claim: prior } as const
    }
    const claim: SendClaim = {
      holderId, claimId: crypto.randomUUID(), draftRevision: row.revision,
      requestId: item.requestId, executionId: item.executionId, phase: 'preparing',
      createdAt: now, expiresAt: now + duration,
    }
    store.put({ ...row, sendClaim: claim })
    return { kind: 'acquired', claim } as const
  })
}

export function updatePreparation(db: IDBDatabase, owner: string, key: string, claim: SendClaim, action: 'release' | 'renew') {
  return transaction(db, ['drafts'], 'readwrite', async tx => {
    const store = tx.objectStore('drafts')
    const row: Stored | undefined = await read(store.get([owner, key]))
    const now = Date.now()
    if (!row || row.revision !== claim.draftRevision || !ownsPreparation(row.sendClaim, claim, now)) return false
    if (action === 'release') delete row.sendClaim
    else row.sendClaim = { ...claim, expiresAt: now + duration }
    store.put(row)
    return true
  })
}

type DeliveryChange =
  | { kind: 'updated' | 'stale'; pending: Pending }
  | { kind: 'released' | 'draftChanged' | 'missing' | 'conflict' }

// A missing HTTP result never releases a submitted identity. Mark only the dispatch
// that was actually checked. A second click must compare and replace that same row.
export function changeDelivery(db: IDBDatabase, owner: string, item: Pending, next: Pending): Promise<DeliveryChange> {
  return transaction(db, ['drafts', 'pendingRequests'], 'readwrite', async tx => {
    const pending = tx.objectStore('pendingRequests')
    const saved: Pending | undefined = await read(pending.get([owner, item.requestId]))
    const drafts = tx.objectStore('drafts')
    const row: Stored | undefined = await read(drafts.get([owner, item.storageKey ?? item.sessionKey]))
    if (!item.draftRevision || row?.revision !== item.draftRevision) return { kind: 'draftChanged' }
    const claim = row.sendClaim
    if (!saved) return { kind: claim ? 'missing' : 'released' }
    if (saved.accepted || saved.recovery || !sameDeliveryIdentity(saved, item) || !sameDeliveryIdentity(next, item) ||
      (claim && (claim.phase !== 'submitted' || claim.requestId !== saved.requestId ||
        claim.draftRevision !== saved.draftRevision || claim.executionId !== saved.executionId ||
        claim.submittedAt !== saved.submittedAt))) return { kind: 'conflict' }
    if (canAdoptSubmission(saved, item)) return { kind: 'stale', pending: saved }
    if (!sameSubmission(saved, item) || !sameDeliveryScope(saved, item)) return { kind: 'conflict' }
    if (next.phase === 'submitted') {
      if (saved.phase !== 'resendable' || item.phase !== 'resendable' ||
        !next.submittedAt || next.submittedAt <= (saved.submittedAt ?? 0)) return { kind: 'conflict' }
    } else if (!sameSubmission(next, item) || !sameDeliveryScope(next, item)) return { kind: 'conflict' }
    if (!claim || next.phase === 'submitted') {
      // Pre-claim V2 records have the original request identity but no holder.
      const submitted: SendClaim = claim ?? {
        holderId: 'recovery', claimId: crypto.randomUUID(), phase: 'submitted',
        createdAt: Date.now(), expiresAt: Date.now(), requestId: item.requestId,
        executionId: item.executionId, draftRevision: item.draftRevision,
      }
      drafts.put({ ...row, sendClaim: { ...submitted, submittedAt: next.submittedAt } })
    }
    const prior = saved as Pending & { expires: number }
    const expires = next.phase === 'submitted' ? Date.now() + ttl : prior.expires
    pending.put({ ...saved, ...next, owner, id: item.requestId, updated: Date.now(), expires })
    return { kind: 'updated', pending: next }
  })
}
