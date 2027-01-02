import type { DocumentScope } from './api/documents'

export function availableIds(scope: DocumentScope) {
  return [...new Set(scope.documents.filter(d => d.available).map(d => d.id))].sort()
}

export function expectedScope(scope: DocumentScope) {
  return {
    expectedScopeVersion: scope.scopeVersion,
    expectedSelectedDocumentIds: scope.mode === 'selected' ? availableIds(scope) : undefined,
  }
}

export interface DraftScopeSnapshot {
  sessionId: string
  mode: DocumentScope['mode']
  scopeVersion: string
  selectedDocumentIds?: string[]
}

export function captureScope(sessionId: string, scope?: DocumentScope): DraftScopeSnapshot | undefined {
  if (!scope?.scopeVersion) return
  return { sessionId, scopeVersion: scope.scopeVersion, mode: scope.mode,
    selectedDocumentIds: scope.mode === 'selected' ? availableIds(scope) : undefined }
}

export function matchesSnapshot(snapshot: DraftScopeSnapshot | undefined, id: string, current: DocumentScope) {
  if (!snapshot || snapshot.sessionId !== id || snapshot.mode !== current.mode ||
    snapshot.scopeVersion !== current.scopeVersion) return false
  return current.mode === 'all' || (Array.isArray(snapshot.selectedDocumentIds) &&
    snapshot.selectedDocumentIds.join(',') === availableIds(current).join(','))
}

export function expectedSnapshot(snapshot: DraftScopeSnapshot) {
  return { expectedScopeVersion: snapshot.scopeVersion, expectedSelectedDocumentIds: snapshot.selectedDocumentIds }
}
