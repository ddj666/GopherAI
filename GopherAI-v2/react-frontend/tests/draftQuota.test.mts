import { test } from 'node:test'
import assert from 'node:assert/strict'
import { nextUsage } from '../src/features/chat/drafts/quota.ts'
import { quota } from '../src/features/chat/drafts/schema.ts'

test('replacement credits only the target, copies count fully, deletion releases once', () => {
  assert.equal(nextUsage(quota, 4, 4), quota)
  assert.throws(() => nextUsage(quota, 0, 1))
  assert.equal(nextUsage(quota, 4, 0), quota - 4)
  assert.throws(() => nextUsage(1, 2, 0))
})
