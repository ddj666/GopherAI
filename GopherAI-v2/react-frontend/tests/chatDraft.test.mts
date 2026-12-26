import assert from 'node:assert/strict'
import test from 'node:test'
import { canClearDraft, hasContent } from '../src/features/chat/drafts/database.ts'

test('delivery acknowledgement can only delete its submitted revision', () => {
  const pending = { requestId: 'q', executionId: 'run', sessionKey: 'S' }
  assert.ok(!canClearDraft(pending, undefined))
  const submitted = { ...pending, draftRevision: 'v1' }
  assert.ok(!canClearDraft(submitted, 'v2'))
  assert.ok(canClearDraft(submitted, 'v1'))
})

test('preserve image and scope even before typing', () => {
  const draft = { question: '', revision: 'x' }
  assert.ok(!hasContent(draft))
  assert.ok(hasContent({ ...draft, image: new File(['a'], 'test.png') }))
  assert.ok(hasContent({ ...draft, documentScope: { mode: 'selected', documents: [] } }))
})
