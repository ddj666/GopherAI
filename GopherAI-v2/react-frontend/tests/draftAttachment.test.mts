import { validImage } from '../src/features/images/imagePolicy.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import { imageMetadata } from '../src/features/chat/drafts/attachments.ts'
import { canSubmit } from '../src/features/chat/drafts/conflict.ts'
import { hasContent } from '../src/features/chat/drafts/database.ts'

test('metadata keeps file-only drafts visible but never submits without a file', () => {
  const draft = { question: '', revision: 'r' }
  const meta = imageMetadata({ ...draft, owner: 'a', id: 'draft:1', image: true, size: 50, expires: 1, updated: 0 })
  assert.equal(meta.imageSize, 50)
  for (const imageState of ['loading', 'missing', 'error'] as const) {
    assert.equal(hasContent({ ...draft, ...meta, imageState }), true)
    assert.equal(canSubmit({ ...draft, ...meta, imageState }), false)
  }
  assert.equal(canSubmit(draft), true)
})

test('restored files obey the same size and format limits as uploads', () => {
  assert.ok(validImage(new File(['a'], 'photo.WEBP')))
  assert.ok(!validImage(new File([], 'photo.jpg')))
  assert.ok(!validImage(new File(['a'], 'photo.jpg', { type: 'text/plain' })))
  assert.ok(!validImage(new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'photo.png')))
})
