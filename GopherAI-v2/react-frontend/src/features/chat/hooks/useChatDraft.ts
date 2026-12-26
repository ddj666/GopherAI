import { useState } from 'react'
import type { Draft } from '../drafts/database'
import { hasContent } from '../drafts/database'
import type { useChat } from './useChat'

const emptyDraft: Draft = { question: '', revision: '' }

export function useChatDraft(chat: ReturnType<typeof useChat>, busy: boolean, documents: Set<string> | null) {
  const { activeId, local, storage, send } = chat
  const [streaming, setStreaming] = useState(false)
  const draft = local.drafts[activeId] ?? emptyDraft
  const selected = draft.documentScope?.mode === 'selected' ? draft.documentScope.documents : undefined
  const invalidScope = draft.scopeState === 'needsSelection' || Boolean(selected && (!selected.length || selected.some(d => !d.available || (documents && !documents.has(d.id)))))

  function updateDraft(update: Partial<Draft>) {
    storage.update(activeId, update)
  }
  function submit(question: string) {
    if (busy || !question.trim() || invalidScope || (draft.attachmentId && !draft.image)) return
    const scope = selected ? { mode: 'selected' as const, documentIds: selected.map(d => d.id) } : undefined
    void send(question, streaming, draft.image, scope, draft.revision)
  }
  const draftTitles = Object.fromEntries(Object.entries(local.drafts)
    .filter(([id, entry]) => id.startsWith('draft:') && hasContent(entry))
    .map(([id, entry]) => [id, entry.question.trim().slice(0, 100) || entry.image?.name || '未发送']))
  return { draftTitles, draft, streaming, setStreaming, updateDraft, submit, invalidScope,
    selectImage: (image?: File) => updateDraft({ image }) }
}
