import type { ReferenceChecks } from '../../documents/useDocumentAvailability'
import { useDocumentScope } from '../../documents/useDocumentScope'
import { captureScope, expectedScope, expectedSnapshot, matchesSnapshot } from '../../documents/scopeSnapshot'
import { isDraft } from '../utils/sessionKey'
import { useEffect, useState } from 'react'
import type { Draft } from '../drafts/database'
import { hasContent } from '../drafts/database'
import type { useChat } from './useChat'

const emptyDraft: Draft = { question: '', revision: '' }

export function useChatDraft(chat: ReturnType<typeof useChat>, busy: boolean, documents: ReadonlySet<string> | null, references: ReferenceChecks) {
  const { activeId, local, storage, send } = chat
  const [streaming, setStreaming] = useState(false)
  const draft = local.drafts[activeId] ?? emptyDraft
  const resendable = !!draft.revision && [...storage.pending.values()].some(item =>
    item.sessionKey === activeId && item.draftRevision === draft.revision && item.phase === 'resendable')
  const editing = Boolean(draft.question || draft.attachmentId || draft.image)
  const range = useDocumentScope(isDraft(activeId) ? undefined : activeId, editing, draft.scopeSnapshot, documents)
  const scopeBlocked = range.blocked || chat.sendError?.kind === 'scope'
  const selected = draft.documentScope?.mode === 'selected' ? draft.documentScope.documents : undefined
  useEffect(() => {
    for (const doc of selected ?? []) references.ensure(doc.id)
  }, [selected, references])
  const invalidScope = (isDraft(activeId) && chat.sendError?.kind === 'documents') || draft.scopeState === 'needsSelection' || Boolean(selected && (!selected.length || selected.some(d => !d.available || references.deleted?.has(d.id))))

  function updateDraft(update: Partial<Draft>) {
    // Never silently rebase a restored draft that predates scope snapshots.
    if (!isDraft(activeId) && !hasContent(draft) && (update.question || update.image)) {
      storage.update(activeId, { ...update, scopeSnapshot: captureScope(activeId, range.scope) })
    } else storage.update(activeId, update)
  }
  function confirmScope(value: Parameters<typeof range.saved>[0]) {
    if (editing && !matchesSnapshot(draft.scopeSnapshot, activeId, value)) {
      storage.update(activeId, { scopeSnapshot: captureScope(activeId, value) })
    }
    range.saved(value)
  }
  const expected = editing && draft.scopeSnapshot ? expectedSnapshot(draft.scopeSnapshot) :
    range.scope ? expectedScope(range.scope) : undefined
  function submit(question: string) {
    if (scopeBlocked || busy || !question.trim() || invalidScope || (draft.attachmentId && !draft.image)) return
    const scope = selected ? { mode: 'selected' as const, documentIds: selected.map(d => d.id) } : undefined
    void send(question, streaming, draft.image, scope, draft.revision, expected)
  }
  const draftTitles = Object.fromEntries(Object.entries(local.drafts)
    .filter(([id, entry]) => id.startsWith('draft:') && hasContent(entry))
    .map(([id, entry]) => [id, entry.question.trim().slice(0, 100) || entry.image?.name || '未发送']))
  return { range, confirmScope, resendable, expected, scopeBlocked, draftTitles, draft, streaming, setStreaming, updateDraft, submit, invalidScope,
    selectImage: (image?: File) => updateDraft({ image }) }
}
