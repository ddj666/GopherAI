import { validImage } from '../../images/imagePolicy.ts'
import { read, transaction, type Draft, type Stored } from './schema.ts'

export const legacyAttachment = 'v1'

export function contentBytes(draft: Pick<Draft, 'question' | 'documentScope' | 'scopeSnapshot'>) {
  return new Blob([draft.question, JSON.stringify(draft.documentScope) ?? '', JSON.stringify(draft.scopeSnapshot) ?? '']).size
}

export function imageMetadata(row: Stored): Partial<Draft> {
  if (!row.image) return {}
  return { imageState: 'loading', attachmentId: row.attachmentId ?? legacyAttachment,
    imageSize: row.imageSize ?? Math.max(0, row.size - contentBytes(row)) }
}

export async function loadImage(db: IDBDatabase, owner: string, key: string, attachmentId: string): Promise<Partial<Draft>> {
  try {
    const row = await transaction(db, ['attachments'], 'readonly', tx =>
      read(tx.objectStore('attachments').get([owner, key])))
    if (!(row?.file instanceof File) || !validImage(row.file) || (row.attachmentId ?? legacyAttachment) !== attachmentId) {
      return { imageState: 'missing' }
    }
    return { image: row.file, imageSize: row.file.size, imageState: 'ready' }
  } catch {
    return { imageState: 'error' }
  }
}
