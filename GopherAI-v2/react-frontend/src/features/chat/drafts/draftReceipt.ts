import { read, transaction, ttl, type Pending, type Stored } from './schema.ts'

// Real requests have string ids. An array id keeps receipts in a separate key
// range in V2. No 'expires' field: older clients ignore them during recovery.
interface Receipt {
  kind: 'receipt'
  owner: string
  id: [string, string]
  outcome: 'accepted' | 'cleared'
  requestId?: string
  executionId?: string
  recordedAt: number
  receiptUntil: number
}

function range(owner: string) {
  return IDBKeyRange.bound([owner, []], [owner, [[]]], false, true)
}

export async function pruneReceipts(tx: IDBTransaction, owner: string, limit = 1000, keep?: Receipt) {
  const store = tx.objectStore('pendingRequests')
  const rows: Receipt[] = await read(store.getAll(range(owner)))
  let count = 0
  const now = Date.now()
  for (const row of rows.sort((a, b) => b.recordedAt - a.recordedAt)) {
    if (row.kind !== 'receipt') continue
    if (keep && row.id[0] === keep.id[0] && row.id[1] === keep.id[1]) continue
    if (row.receiptUntil <= now || ++count > limit) store.delete([owner, row.id])
  }
}

export async function recordReceipt(tx: IDBTransaction, owner: string, key: string, revision: string, item?: Pending) {
  const store = tx.objectStore('pendingRequests')
  const now = Date.now()
  const row: Receipt = { kind: 'receipt', owner, id: [key, revision], recordedAt: now, receiptUntil: now + ttl,
    ...(item ? { outcome: 'accepted', requestId: item.requestId, executionId: item.executionId }
      : { outcome: 'cleared' }) }
  store.put(row)
  if (await read(store.count(range(owner))) > 1000) await pruneReceipts(tx, owner, 899, row)
}

export async function readReceipt(tx: IDBTransaction, owner: string, key: string, revision: string) {
  const row: Receipt | undefined = await read(tx.objectStore('pendingRequests').get([owner, [key, revision]]))
  return row?.kind === 'receipt' && row.receiptUntil > Date.now() ? row : undefined
}

export function inspectDraft(db: IDBDatabase, owner: string, key: string, revision: string) {
  return transaction(db, ['drafts', 'pendingRequests'], 'readonly', async tx => {
    const current: Stored | undefined = await read(tx.objectStore('drafts').get([owner, key]))
    const receipt = await readReceipt(tx, owner, key, revision)
    const claim = current?.revision === revision ? current.sendClaim : undefined
    const id = receipt?.requestId ?? (claim?.phase === 'submitted' ? claim.requestId : undefined)
    const saved: Pending | undefined = id ? await read(tx.objectStore('pendingRequests').get([owner, id])) : undefined
    const submission = saved && claim && saved.executionId === claim.executionId && saved.requestId === claim.requestId &&
      saved.submittedAt === claim.submittedAt && saved.draftRevision === revision &&
      (saved.storageKey ?? saved.sessionKey) === key ? saved : undefined
    return { revision: current?.revision, receipt, pending: Boolean(saved), submission }
  })
}
