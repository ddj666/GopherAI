import type { DocumentScope } from '../../documents/api/documents'

export type ImageState = 'none' | 'loading' | 'ready' | 'missing' | 'error'
export interface Draft {
  question: string
  image?: File
  attachmentId?: string
  imageState?: ImageState
  imageSize?: number
  documentScope?: DocumentScope
  scopeSnapshot?: import('../../documents/scopeSnapshot').DraftScopeSnapshot
  scopeState?: 'ready' | 'needsSelection'
  sourceSessionId?: string
  revision: string
}
export interface Pending {
  expectedExecutionId?: string
  accepted?: boolean
  recovery?: import('./pendingRecovery.ts').RecoveryMetadata
  phase?: 'submitted' | 'uncertain' | 'resendable'
  expectedScopeVersion?: string
  expectedSelectedDocumentIds?: string[]
  submittedAt?: number
  imageId?: string
  requestId: string
  executionId: string
  sessionKey: string
  draftRevision?: string
  storageKey?: string
}
export interface Stored extends Omit<Draft, 'image' | 'imageState'> {
  owner: string
  id: string
  expires: number
  updated: number
  size: number
  image: boolean
  sendClaim?: import('./sendClaim.ts').SendClaim
}
export const stores = ['drafts', 'attachments', 'pendingRequests']
export const ttl = 7 * 86400000
export const quota = 30 * 1024 * 1024
export const compatibility = import.meta.env?.MODE === 'draft-compat'

export function openDrafts(onBlocked?: () => void, onChange?: () => void) {
  return new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open('gopherai-chat', 2)
    req.onupgradeneeded = () => {
      const db = req.result
      for (const name of stores) {
        if (db.objectStoreNames.contains(name)) continue
        const store = db.createObjectStore(name, { keyPath: ['owner', 'id'] })
        store.createIndex('owner', 'owner')
        store.createIndex('expires', 'expires')
      }
      if (!db.objectStoreNames.contains('draftUsage')) db.createObjectStore('draftUsage', { keyPath: 'owner' })
    }
    req.onerror = () => reject(req.error)
    req.onblocked = () => onBlocked?.()
    req.onsuccess = () => {
      const db = req.result
      db.onversionchange = () => { db.close(); onChange?.() }
      resolve(db)
    }
  })
}

export function read<T>(req: IDBRequest<T>) {
  return new Promise<T>((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

// Only await requests belonging to this transaction inside fn.
export async function transaction<T>(db: IDBDatabase, names: string[], mode: IDBTransactionMode,
  fn: (tx: IDBTransaction) => Promise<T>) {
  const tx = db.transaction(names, mode)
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
