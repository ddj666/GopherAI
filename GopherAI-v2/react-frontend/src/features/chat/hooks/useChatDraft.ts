import { useState } from 'react'
import type { DocumentScope } from '../../documents/api/documents'
import type { useChat } from './useChat'

interface MessageDraft {
  question: string
  image?: File
  documentScope?: DocumentScope
}

const emptyDraft: MessageDraft = { question: '' }

export function useChatDraft(activeId: string, busy: boolean, send: ReturnType<typeof useChat>['send']) {
  const [drafts, setDrafts] = useState<Record<string, MessageDraft>>({})
  const [streaming, setStreaming] = useState(false)
  const draft = drafts[activeId] ?? emptyDraft

  function updateDraft(update: Partial<MessageDraft>) {
    setDrafts((current) => ({
      ...current,
      [activeId]: { ...(current[activeId] ?? emptyDraft), ...update },
    }))
  }

  function selectImage(image?: File) {
    updateDraft({ image })
  }

  function submit(question: string) {
    if (busy || !question.trim()) return
    const scope = draft.documentScope?.mode === 'selected'
      ? { mode: 'selected' as const, documentIds: draft.documentScope.documents.map(({ id }) => id) }
      : undefined
    void send(question, streaming, draft.image, scope).then((sent) => {
      if (!sent) return
      setDrafts((current) => {
        const original = current[activeId]
        if (original !== draft) return current
        const next = { ...current }
        delete next[activeId]
        return next
      })
    })
  }

  return { draft, streaming, setStreaming, updateDraft, selectImage, submit }
}
