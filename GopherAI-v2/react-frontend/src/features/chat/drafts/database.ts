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
    await account(tx, owner, 0, 0, true)
  })
}

export function hasContent(draft: Draft) {
  return Boolean(draft.question || draft.image || draft.attachmentId || draft.documentScope?.mode === 'selected')
}

export function loadPending(db: IDBDatabase, owner: string) {
  return transaction(db, ['pendingRequests'], 'readonly', async tx => {
    const rows = await read(tx.objectStore('pendingRequests').index('owner').getAll(owner))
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
  return transaction(db, ['drafts', 'draftUsage', 'attachments'], 'readwrite', async tx => {
    const store = tx.objectStore('drafts')
    const current: Stored | undefined = await read(store.get([owner, key]))
    const conflict = current?.revision !== expected && current?.revision !== draft.revision
    if (!hasContent(draft)) {
      if (!conflict && current) await remove(tx, current)
      return { id: key, conflict, original: current }
    }
    const id = conflict ? 'draft:' + crypto.randomUUID() : key
    const copy = conflict ? conflictCopy(key, draft) : draft
    const scope = id.startsWith('draft:') ? copy.documentScope : undefined
    const target = conflict ? undefined : current
    const attachmentId = draft.attachmentId ?? (draft.image ? crypto.randomUUID() : undefined)
    const imageSize = attachmentId ? draft.image?.size ?? draft.imageSize ?? 0 : 0
    const size = contentBytes({ question: draft.question, documentScope: scope }) + imageSize
    await account(tx, owner, target?.size, size)
    const updated = Date.now()
    const base = { owner, id, updated, expires: updated + ttl }
    const row: Stored = { ...base, scopeState: copy.scopeState, sourceSessionId: copy.sourceSessionId,
      question: draft.question, documentScope: scope, revision: draft.revision,
      size, attachmentId, imageSize, image: Boolean(attachmentId) }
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

export function matchesRevision(db: IDBDatabase, owner: string, key: string, expected?: string) {
  return transaction(db, ['drafts'], 'readonly', async tx =>
    (await read(tx.objectStore('drafts').get([owner, key])))?.revision === expected)
}

export function remember(db: IDBDatabase, owner: string, item: Pending, expected?: string) {
  return transaction(db, ['drafts', 'pendingRequests'], 'readwrite', async tx => {
    if (item.draftRevision) {
      const current = await read(tx.objectStore('drafts').get([owner, item.sessionKey]))
      if (current?.revision !== expected) return false
    }
    tx.objectStore('pendingRequests').put({ owner, id: item.requestId, ...item, updated: Date.now(), expires: Date.now() + ttl })
    return true
  })
}

export function settle(db: IDBDatabase, owner: string, item: Pending, accepted: boolean, terminal: boolean) {
  return atomic(db, async tx => {
    const pending = tx.objectStore('pendingRequests')
    const saved = await read(pending.get([owner, item.requestId]))
    if (saved && saved.executionId !== item.executionId) return
    if (terminal) pending.delete([owner, item.requestId])
    if (!accepted || !item.draftRevision) return
    const key = item.storageKey ?? item.sessionKey
    const current = await read(tx.objectStore('drafts').get([owner, key]))
    if (current && canClearDraft(item, current.revision)) await remove(tx, current)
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
