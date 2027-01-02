import { pruneReceipts, readReceipt, recordReceipt } from './draftReceipt.ts'
import { canAdoptSubmission, sameSubmission } from './sendIdentity.ts'
import { classifyPending, observeRecovery } from './pendingRecovery.ts'
import { ownsPreparation, type SendClaim } from './sendClaim.ts'
import { account } from './quota.ts'
import { contentBytes, legacyAttachment, loadImage } from './attachments.ts'
import { conflictCopy, storedDraft } from './conflict.ts'
import { compatibility, stores, ttl, read, transaction, type Draft, type Pending, type Stored } from './schema.ts'
export { openDrafts, type Draft, type Pending } from './schema.ts'
export type Delivery = 'accepted' | 'rejected' | 'unknown' | 'unsaved'

function atomic<T>(db: IDBDatabase, fn: (tx: IDBTransaction) => Promise<T>) {
  return transaction(db, [...stores, 'draftUsage'], 'readwrite', fn)
}

export function canClearDraft(item: Pending, current?: string) {
  return Boolean(item.draftRevision && item.draftRevision === current)
}

async function remove(tx: IDBTransaction, row: Stored) {
  await account(tx, row.owner, row.size)
  tx.objectStore('drafts').delete([row.owner, row.id])
  if (row.image) tx.objectStore('attachments').delete([row.owner, row.id])
}

// Attachment timestamps may predate a renewed draft. The parent controls retention.
export function maintain(db: IDBDatabase, owner: string) {
  return atomic(db, async tx => {
    const drafts = tx.objectStore('drafts')
    const cutoff = IDBKeyRange.upperBound(Date.now())
    for (const key of await read(drafts.index('expires').getAllKeys(cutoff))) {
      const row: Stored = await read(drafts.get(key))
      await remove(tx, row)
    }
    for (const name of ['attachments', 'pendingRequests']) {
      const store = tx.objectStore(name)
      for (const key of await read(store.index('expires').getAllKeys(cutoff))) {
        if (name === 'attachments' && (await read(drafts.get(key)))?.image) continue
        store.delete(key)
      }
    }
    await pruneReceipts(tx, owner)
    await account(tx, owner, 0, 0, true)
  })
}

export function hasContent(draft: Draft) {
  return Boolean(draft.question || draft.image || draft.attachmentId || draft.documentScope?.mode === 'selected')
}

export function loadPending(db: IDBDatabase, owner: string) {
  return transaction(db, ['pendingRequests'], 'readonly', async tx => {
    const ids = IDBKeyRange.bound([owner, ''], [owner, []], false, true)
    const rows = await read(tx.objectStore('pendingRequests').getAll(ids))
    return rows.filter(row => row.expires > Date.now()) as Pending[]
  })
}

export async function loadDrafts(db: IDBDatabase, owner: string) {
  const rows: Stored[] = await transaction(db, ['drafts'], 'readonly', tx =>
    read(tx.objectStore('drafts').index('owner').getAll(owner)))
  const drafts: Record<string, Draft> = {}
  for (const row of rows.sort((a, b) => b.updated - a.updated)) {
    if (row.expires <= Date.now()) continue
    const draft = storedDraft(row)
    if (compatibility && draft.attachmentId) Object.assign(draft, await loadImage(db, owner, row.id, draft.attachmentId))
    drafts[row.id] = draft
  }
  return { drafts }
}

// Compare and save in one transaction. A stale tab cannot erase the other tab's edit.
export function saveDraft(db: IDBDatabase, owner: string, key: string, draft: Draft, expected?: string) {
  return atomic(db, async tx => {
    const store = tx.objectStore('drafts')
    const current: Stored | undefined = await read(store.get([owner, key]))
    const conflict = current?.revision !== expected && current?.revision !== draft.revision
    if (!hasContent(draft)) {
      if (!conflict && current) {
        await recordReceipt(tx, owner, key, current.revision)
        await remove(tx, current)
        return { id: key, conflict, clearedRevision: current.revision }
      }
      return { id: key, conflict, original: current }
    }
    // A send-time conflict copy may race a receipt or deletion after inspection.
    if (conflict && expected === draft.revision &&
      (!current || await readReceipt(tx, owner, key, draft.revision))) return { id: key, conflict, recheck: true }
    const id = conflict ? 'draft:' + crypto.randomUUID() : key
    const copy = conflict ? conflictCopy(key, draft) : draft
    const scope = id.startsWith('draft:') ? copy.documentScope : undefined
    const scopeSnapshot = id.startsWith('draft:') ? undefined : copy.scopeSnapshot
    const target = conflict ? undefined : current
    const attachmentId = draft.attachmentId ?? (draft.image ? crypto.randomUUID() : undefined)
    const imageSize = attachmentId ? draft.image?.size ?? draft.imageSize ?? 0 : 0
    const size = contentBytes({ question: draft.question, documentScope: scope, scopeSnapshot }) + imageSize
    await account(tx, owner, target?.size, size)
    const updated = Date.now()
    const base = { owner, id, updated, expires: updated + ttl }
    const row: Stored = { ...base, scopeState: copy.scopeState, sourceSessionId: copy.sourceSessionId,
      question: draft.question, documentScope: scope, scopeSnapshot, revision: draft.revision,
      size, attachmentId, imageSize, image: Boolean(attachmentId) }
    if (target?.revision === row.revision && target.sendClaim) row.sendClaim = target.sendClaim
    store.put(row)
    const files = tx.objectStore('attachments')
    const oldId = target?.image ? target.attachmentId ?? legacyAttachment : undefined
    if (attachmentId && draft.image && (attachmentId !== oldId || compatibility)) {
      files.put({ ...base, attachmentId, file: draft.image })
    } else if (!attachmentId && target?.image) {
      files.delete([owner, id])
    } else if (conflict && attachmentId && !draft.image) {
      // The original may already have a different file. Never copy that file.
      const source = await read(files.get([owner, key]))
      if (source?.file instanceof File && (source.attachmentId ?? legacyAttachment) === attachmentId) {
        files.put({ ...base, attachmentId, file: source.file })
      }
    }
    return { id, conflict, original: current }
  })
}

export function remember(db: IDBDatabase, owner: string, item: Pending, expected?: string, claim?: SendClaim) {
  return transaction(db, ['drafts', 'pendingRequests'], 'readwrite', async tx => {
    if (item.expectedExecutionId !== undefined) {
      const saved: Pending | undefined = await read(tx.objectStore('pendingRequests').get([owner, item.requestId]))
      // Another tab may already have posted the replacement. Keep its identity even before the POST arrives.
      if (saved && saved.executionId !== item.expectedExecutionId) {
        if (saved.accepted || saved.expectedExecutionId !== item.expectedExecutionId ||
          saved.sessionKey !== item.sessionKey || saved.executionId !== item.executionId ||
          saved.imageId !== item.imageId || !saved.submittedAt || Date.now() < saved.submittedAt + 30_000) return false
      }
    }
    if (item.draftRevision) {
      const current = await read(tx.objectStore('drafts').get([owner, item.sessionKey]))
      if (!current || current.revision !== expected || current.revision !== item.draftRevision) return false
      if (claim) {
        if (item.requestId !== claim.requestId || item.executionId !== claim.executionId ||
          !ownsPreparation(current.sendClaim, claim, Date.now())) return false
        tx.objectStore('drafts').put({ ...current, sendClaim: { ...claim, phase: 'submitted', submittedAt: item.submittedAt } })
      } else if (current.sendClaim) return false
    }
    tx.objectStore('pendingRequests').put({ owner, id: item.requestId, ...item, updated: Date.now(), expires: Date.now() + ttl })
    return true
  })
}

// Read both stores in a single view. An old tab may still display a draft
// after a different tab has cleared, changed or submitted it.
export function inspectRecovery(db: IDBDatabase, owner: string, item: Pending) {
  return transaction(db, ['drafts', 'pendingRequests'], 'readonly', async tx => {
    const key = item.storageKey ?? item.sessionKey
    const saved: Pending | undefined = await read(tx.objectStore('pendingRequests').get([owner, item.requestId]))
    if (saved && (canAdoptSubmission(saved, item) || saved.executionId !== item.executionId)) {
      return { kind: 'changed', saved } as const
    }
    const draft: Stored | undefined = item.draftRevision ? await read(tx.objectStore('drafts').get([owner, key])) : undefined
    const receipt = item.draftRevision && await readReceipt(tx, owner, key, item.draftRevision)
    const same = saved && sameSubmission(saved, item)
    if (!saved && draft && draft.revision === item.draftRevision && !draft.sendClaim && !receipt) {
      return { kind: 'released' } as const
    }
    const accepted = item.accepted || (same && saved.accepted) ||
      (receipt && receipt.outcome === 'accepted' && receipt.requestId === item.requestId)
    const kind = accepted ? 'processing' : same ? classifyPending(saved, draft?.revision) : 'queryOnly'
    return { kind, recovery: same ? saved.recovery : undefined } as const
  })
}

// Never renew the seven-day retention timestamp on a read. Repeat observations
// from two tabs within the same window count only once.
export function observePending(db: IDBDatabase, owner: string, item: Pending, missing: boolean, now: number) {
  return transaction(db, ['drafts', 'pendingRequests'], 'readwrite', async tx => {
    const requests = tx.objectStore('pendingRequests')
    const saved: Pending | undefined = await read(requests.get([owner, item.requestId]))
    if (!saved || saved.accepted || !sameSubmission(saved, item)) return
    if (saved.draftRevision) {
      const key = saved.storageKey ?? saved.sessionKey
      const draft: Stored | undefined = await read(tx.objectStore('drafts').get([owner, key]))
      // A stale or unsaved local edit must not revoke another tab's original draft.
      if (draft?.revision === saved.draftRevision) return
      if ((await readReceipt(tx, owner, key, saved.draftRevision))?.outcome === 'accepted') return
    }
    const recovery = observeRecovery(saved.recovery, missing, now)
    requests.put({ ...saved, recovery, phase: 'uncertain' })
    return recovery
  })
}

export function settle(db: IDBDatabase, owner: string, item: Pending, accepted: boolean, terminal: boolean) {
  return atomic(db, async tx => {
    const pending = tx.objectStore('pendingRequests')
    const saved = await read(pending.get([owner, item.requestId]))
    if (saved && (saved.executionId !== item.executionId ||
      (!accepted && saved.submittedAt !== item.submittedAt))) return false
    const key = item.storageKey ?? item.sessionKey
    const current: Stored | undefined = item.draftRevision && await read(tx.objectStore('drafts').get([owner, key]))
    const same = current && canClearDraft(item, current.revision)
    const claim = same && current.sendClaim
    if (claim && (claim.requestId !== item.requestId || claim.executionId !== item.executionId)) return false
    if (terminal) pending.delete([owner, item.requestId])
    else if (accepted && saved) pending.put({ ...saved, accepted: true, recovery: undefined, phase: 'submitted' })
    if (accepted && item.draftRevision) {
      await recordReceipt(tx, owner, key, item.draftRevision, item)
      if (same) await remove(tx, current)
    } else if (terminal && claim && current) {
      delete current.sendClaim
      tx.objectStore('drafts').put(current)
    }
    return true
  })
}

export function forgetOwner(db: IDBDatabase, owner: string) {
  return atomic(db, async tx => {
    tx.objectStore('draftUsage').delete(owner)
    for (const name of stores) {
      const store = tx.objectStore(name)
      for (const key of await read(store.index('owner').getAllKeys(owner))) store.delete(key)
    }
  })
}
