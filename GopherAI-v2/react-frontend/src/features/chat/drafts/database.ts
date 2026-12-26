import type { DocumentScope } from '../../documents/api/documents'

export interface Draft {
  question: string
  image?: File
  documentScope?: DocumentScope
  revision: string
}
export interface Pending {
  requestId: string
  executionId: string
  sessionKey: string
  draftRevision?: string
  storageKey?: string
}
export type Delivery = 'accepted' | 'rejected' | 'unknown' | 'unsaved'
interface RecordBase {
  owner: string
  id: string
  expires: number
  updated: number
}
interface Stored extends RecordBase {
  revision: string
  question: string
  documentScope?: DocumentScope
  size: number
  image: boolean
}
const stores = ['drafts', 'attachments', 'pendingRequests']
const ttl = 7 * 86400000
const quota = 30 * 1024 * 1024

export function openDrafts() {
  return new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open('gopherai-chat', 1)
    req.onupgradeneeded = () => {
      for (const name of stores) {
        const db = req.result.createObjectStore(name, { keyPath: ['owner', 'id'] })
        db.createIndex('owner', 'owner')
        db.createIndex('expires', 'expires')
      }
    }
    req.onerror = req.onblocked = () => reject(new Error('无法打开草稿库'))
    req.onsuccess = () => {
      const db = req.result
      db.onversionchange = () => db.close()
      resolve(db)
    }
  })
}

function read<T>(req: IDBRequest<T>) {
  return new Promise<T>((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

async function atomic<T>(db: IDBDatabase, fn: (tx: IDBTransaction) => Promise<T>) {
  const tx = db.transaction(stores, 'readwrite')
  const done = new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error ?? new Error('草稿保存已中止'))
  })
  try {
    const result = await fn(tx)
    await done
    return result
  } catch (error) {
    try { tx.abort() } catch { /* already closed */ }
    await done.catch(() => undefined)
    throw error
  }
}

export function canClearDraft(item: Pending, current?: string) {
  return Boolean(item.draftRevision && item.draftRevision === current)
}

function remove(tx: IDBTransaction, owner: string, id: string) {
  tx.objectStore('drafts').delete([owner, id])
  tx.objectStore('attachments').delete([owner, id])
}

export function hasContent(draft: Draft) {
  return Boolean(draft.question || draft.image || draft.documentScope?.mode === 'selected')
}

export function loadDrafts(db: IDBDatabase, owner: string) {
  return atomic(db, async tx => {
    for (const name of stores) {
      const store = tx.objectStore(name)
      for (const key of await read(store.index('expires').getAllKeys(IDBKeyRange.upperBound(Date.now())))) store.delete(key)
    }
    const pending: Pending[] = await read(tx.objectStore('pendingRequests').index('owner').getAll(owner))
    const rows: Stored[] = await read(tx.objectStore('drafts').index('owner').getAll(owner))
    const drafts: Record<string, Draft> = {}
    for (const row of rows.sort((a, b) => b.updated - a.updated)) {
      const image = row.image ? (await read(tx.objectStore('attachments').get([owner, row.id])))?.file : undefined
      if (row.image && !(image instanceof File)) throw new Error('草稿图片丢失，请重新选择')
      drafts[row.id] = { question: row.question, documentScope: row.documentScope, revision: row.revision, image }
    }
    return { drafts, pending }
  })
}

// Compare and save in one transaction. A stale tab cannot erase the other tab's edit.
export function saveDraft(db: IDBDatabase, owner: string, key: string, draft: Draft, expected?: string) {
  return atomic(db, async tx => {
    const store = tx.objectStore('drafts')
    const rows: Stored[] = await read(store.index('owner').getAll(owner))
    const current = rows.find(row => row.id === key)
    const conflict = current?.revision !== expected && current?.revision !== draft.revision
    if (!hasContent(draft)) {
      if (!conflict) remove(tx, owner, key)
      return { id: key, conflict }
    }
    const id = conflict ? 'draft:' + crypto.randomUUID() : key
    let scope = draft.documentScope
    if (!key.startsWith('draft:')) {
      // The conflict copy opens as a new conversation and must not inherit all files silently.
      scope = conflict ? { mode: 'selected', documents: [] } : undefined
    }
    const size = new Blob([draft.question, JSON.stringify(scope) ?? '']).size + (draft.image?.size ?? 0)
    if (rows.reduce((sum, row) => sum + (row.id === id ? 0 : row.size), size) > quota) throw new Error('草稿容量不足')
    const base = { owner, id, updated: Date.now(), expires: Date.now() + ttl }
    store.put({ ...base, question: draft.question, documentScope: scope, revision: draft.revision, size, image: !!draft.image })
    if (draft.image) tx.objectStore('attachments').put({ ...base, file: draft.image })
    else tx.objectStore('attachments').delete([owner, id])
    return { id, conflict }
  })
}

export function remember(db: IDBDatabase, owner: string, item: Pending) {
  return atomic(db, async tx => {
    tx.objectStore('pendingRequests').put({ owner, id: item.requestId, ...item, updated: Date.now(), expires: Date.now() + ttl })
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
    if (canClearDraft(item, current?.revision)) remove(tx, owner, key)
  })
}

export function forgetOwner(db: IDBDatabase, owner: string) {
  return atomic(db, async tx => {
    for (const name of stores) {
      const store = tx.objectStore(name)
      for (const key of await read(store.index('owner').getAllKeys(owner))) store.delete(key)
    }
  })
}
