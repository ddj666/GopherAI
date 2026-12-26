import assert from 'node:assert/strict'
import test from 'node:test'
import { acceptSnapshot, intervalMs } from '../src/features/chat/utils/progressPolicy.ts'

test('ordinary polling backs off and resets on new evidence', () => {
  let delay = 0, count = 0
  for (let time = 800; time < 30000; time += delay) {
    delay = intervalMs(delay, count++ === 0, true)
  }
  assert.ok(count <= 12)
  assert.equal(intervalMs(4000, true, true), 1000)
  assert.equal(intervalMs(1000, true, false), 4000)
  assert.equal(acceptSnapshot(2, { revision: 3, changed: true, statusOnly: true }), false)
  assert.equal(acceptSnapshot(2, { revision: 1, changed: true }), false)
  assert.ok(acceptSnapshot(2, { revision: 3, changed: true }))
})
