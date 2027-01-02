import { compatibility, quota, read, type Stored } from './schema.ts'

export function nextUsage(used: number, previous: number, size: number) {
  const next = used - previous + size
  if (!Number.isSafeInteger(next) || next < 0) throw new Error('草稿容量统计无效')
  if (next > quota && next > used) throw new Error('草稿容量不足')
  return next
}

// Read the counter before changing drafts. IndexedDB serializes transactions on the same stores.
export async function account(tx: IDBTransaction, owner: string, previous = 0, size = 0, rebuild = false) {
  const usage = tx.objectStore('draftUsage')
  const record = await read(usage.get(owner))
  let used = record?.bytes
  if (rebuild || compatibility || record?.version !== 1 || !Number.isSafeInteger(used) || used < previous || used > quota) {
    const rows: Stored[] = await read(tx.objectStore('drafts').index('owner').getAll(owner))
    used = rows.reduce((total, row) => total + row.size, 0)
  }
  const bytes = nextUsage(used, previous, size)
  if (record?.version !== 1 || record.bytes !== bytes) usage.put({ owner, version: 1, bytes })
}
