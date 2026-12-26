import test from 'node:test'
import assert from 'node:assert/strict'
import { canSubmit, conflictCopy, storedDraft } from '../src/features/chat/drafts/conflict.ts'

test('editing a session conflict repeatedly keeps the guard until explicit selection', () => {
  let copy = conflictCopy('S', { question: 'question', revision: 'r' })
  for (let i = 0; i < 20; i++) copy = { ...copy, question: copy.question + i }
  assert.equal(copy.sourceSessionId, 'S')
  assert.equal(canSubmit(copy), false)
  assert.equal(canSubmit({ ...copy, scopeState: 'ready', documentScope: { mode: 'all', documents: [] } }), true)
  assert.equal(canSubmit(conflictCopy('draft:1', copy)), false)
})

test('legacy empty selection is not permission to send all documents', () => {
  const draft = storedDraft({ owner: 'a', id: 'draft:1', revision: 'r', question: 'q', size: 1,
    expires: 0, updated: 0, image: false, documentScope: { mode: 'selected', documents: [] } })
  assert.equal(draft.scopeState, 'needsSelection')
  assert.equal(canSubmit(draft), false)
})
