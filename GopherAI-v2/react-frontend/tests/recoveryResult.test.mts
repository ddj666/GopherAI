import test from 'node:test'
import assert from 'node:assert/strict'
import { belongsTo, isFinal } from '../src/features/chat/utils/recoveryResult.ts'
const task = { requestId: 'r', executionId: 'e', destination: 's' }
const result = { requestId: 'r', executionId: 'e', sessionId: 's', question: 'q', userMessageId: 1, status: 'processing' as const }

test('recovery is scoped to the current turn execution and session', () => {
  assert.ok(belongsTo(task, result))
  for (const key of ['executionId', 'sessionId', 'requestId']) assert.ok(!belongsTo(task, { ...result, [key]: 'stale' }))
})

test('progress terminal is not a complete answer without the saved reply', () => {
  assert.ok(!isFinal(result))
  assert.ok(!isFinal({ ...result, status: 'completed' }))
  assert.ok(isFinal({ ...result, status: 'completed', replyId: 2 }))
  assert.ok(isFinal({ ...result, status: 'stopped' }))
})
