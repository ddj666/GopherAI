import type { Draft, Pending } from './schema.ts'

// A delivery retry keeps both IDs. Only explicit regeneration starts another execution.
export function deliveryIdentity(replay?: Pending, previousId?: string) {
  return {
    requestId: replay?.requestId ?? previousId ?? crypto.randomUUID(),
    executionId: replay?.executionId ?? crypto.randomUUID(),
  }
}

export function sameDeliveryIdentity(saved: Pending, item: Pending) {
  return saved.imageId === item.imageId && saved.requestId === item.requestId && saved.executionId === item.executionId &&
    saved.draftRevision === item.draftRevision &&
    (saved.storageKey ?? saved.sessionKey) === (item.storageKey ?? item.sessionKey)
}

export function sameSubmission(saved: Pending | undefined, item: Pending) {
  return !!saved && sameDeliveryIdentity(saved, item) && saved.submittedAt === item.submittedAt
}

// A legacy formal draft may acquire a scope on explicit confirmation in another tab.
export function canAdoptSubmission(saved: Pending, item: Pending) {
  if (!sameDeliveryIdentity(saved, item)) return false
  const newer = (saved.submittedAt ?? 0) > (item.submittedAt ?? 0)
  if (!sameDeliveryScope(saved, item)) {
    return newer && !item.sessionKey.startsWith('draft:') && !item.expectedScopeVersion &&
      !item.expectedSelectedDocumentIds && !!saved.expectedScopeVersion
  }
  return newer || (sameSubmission(saved, item) && saved.phase === 'resendable' && item.phase !== 'resendable')
}

export function sameDeliveryScope(item: Pending, expected?: Pick<Pending, 'expectedScopeVersion' | 'expectedSelectedDocumentIds'>) {
  // Older clients didn't persist a scope. The caller must confirm it separately.
  return item.expectedScopeVersion === expected?.expectedScopeVersion &&
    item.expectedSelectedDocumentIds?.join(',') === expected?.expectedSelectedDocumentIds?.join(',')
}

// A legacy formal draft can acquire its first scope snapshot by explicit
// confirmation. Its question and attachment still belong to the same delivery.
export function keepDeliveryRevision(current: Draft | undefined, patch: Partial<Draft>) {
  return !!current?.revision && !current.scopeSnapshot && !!patch.scopeSnapshot &&
    Object.keys(patch).length === 1
}

export function confirmedLegacyScope(item: Pending, current?: Draft) {
  const scope = current?.scopeSnapshot
  return Boolean(scope && scope.sessionId === item.sessionKey && current?.revision === item.draftRevision &&
    !item.expectedScopeVersion && !item.expectedSelectedDocumentIds && !item.sessionKey.startsWith('draft:'))
}
