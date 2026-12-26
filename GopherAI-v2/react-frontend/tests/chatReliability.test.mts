import assert from 'node:assert/strict'
import test from 'node:test'
import { confirmStop } from '../src/features/chat/utils/confirmStop.ts'
import { recoveryFor } from '../src/features/chat/utils/recovery.ts'
import type { ChatResult } from '../src/features/chat/api/chat.ts'

for (const mode of ['remote', 'timeout', 'stale', 'lost', 'late']) {
  test('stop once and reconcile ' + mode, async () => {
    let posts = 0, reads = 0
    const result = (status: string, executionId = 'e') => ({ status, executionId }) as ChatResult
    const r = await confirmStop('e', async () => {
      posts++
      if (mode === 'lost') throw new Error('response lost')
      return result(mode === 'late' ? 'completed' : 'processing')
    }, async () => {
      reads++
      if (mode === 'stale') return result('stopped', 'old')
      return result(reads > 1 && mode !== 'timeout' ? 'stopped' : 'processing')
    }, new AbortController().signal, async () => {})
    assert.equal(posts, 1)
    assert.equal(r?.status, mode === 'late' ? 'completed' : ['stale', 'timeout'].includes(mode) ? undefined : 'stopped')
    if (mode === 'timeout') assert.equal(reads, 6)
  })
}
test('structured recovery ignores stale localized text', () => {
  for (const [errorCode, action] of [['generation_interrupted', 'retry'], ['budget_exceeded', 'newSession'], ['image_missing', 'image']]) {
    const question = { id: 'q', role: 'user' as const, content: '', status: 'failed' as const, errorCode, error: '找不到这张图片，请重新上传后发送。' }
    assert.equal(recoveryFor({ key: 'q', question })?.action, action)
    assert.equal(recoveryFor({ key: 'q', question: { ...question, status: 'unknown' } })?.action, 'check')
  }
})
