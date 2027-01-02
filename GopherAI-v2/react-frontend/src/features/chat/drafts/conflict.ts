import { imageMetadata } from './attachments.ts'
import type { Draft, Stored } from './schema.ts'

export function conflictCopy(key: string, draft: Draft): Draft {
  if (key.startsWith('draft:')) return draft
  return { ...draft, scopeSnapshot: undefined, sourceSessionId: key, scopeState: 'needsSelection',
    documentScope: { mode: 'selected', documents: [] } }
}

export function storedDraft(row: Stored): Draft {
  const { question, documentScope, revision, scopeState, sourceSessionId } = row
  const protectedScope = documentScope?.mode === 'selected' && !documentScope.documents.length
  return { ...imageMetadata(row), scopeSnapshot: row.scopeSnapshot, question, documentScope, revision, sourceSessionId, scopeState: protectedScope ? 'needsSelection' : scopeState }
}

export function canSubmit(draft?: Draft) {
  if (!draft || draft.scopeState === 'needsSelection') return false
  if (draft.imageState && draft.imageState !== 'none' && !draft.image) return false
  const scope = draft.documentScope
  return scope?.mode !== 'selected' || (scope.documents.length > 0 && scope.documents.every(d => d.available))
}
