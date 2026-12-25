import assert from 'node:assert/strict'
import test from 'node:test'
import { readChatStream } from '../src/features/chat/api/readChatStream.ts'
import { recoveryFor } from '../src/features/chat/utils/recovery.ts'
import type { ToolStep } from '../src/features/chat/api/chat.ts'

const ids = { requestId: 'r', sessionId: 's', executionId: 'e' }
const frame = (event: string, data: object) => 'event: ' + event + '\r\ndata: ' + JSON.stringify(data) + '\r\n\r\n'
const start = frame('start', { ...ids, status: 'processing', userMessageId: 7 })
const delta = (sequence: number, content: string) => frame('delta', { sequence, content })
const done = frame('done', { ...ids, replyId: 8, deltaCount: 2, contentBytes: 6 })
const a = delta(1, '杭')
const b = delta(2, '州')

function read(s: string, expected = 'e') {
  const data = new TextEncoder().encode(s)
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      for (let i = 0; i < data.length; i += 7) controller.enqueue(data.slice(i, i + 7))
      controller.close()
    },
  })
  return readChatStream(stream, 'r', () => {}, expected)
}

test('split UTF-8, CRLF, legacy streams and stop remain readable', async () => {
  assert.equal((await read(start + a + b + done)).Information, '杭州')
  const legacy = frame('delta', { content: '天气' }) + frame('done', { ...ids, replyId: 8 })
  assert.equal((await read(start + legacy)).Information, '天气')
  assert.equal((await read(start + a + frame('stopped', { ...ids, status: 'stopped' }))).status, 'stopped')
})

for (const [name, parts] of Object.entries({
  'missing first': b, 'missing last': a, duplicate: a + a, reordered: b + a,
  'missing all': '', 'short content': a + delta(2, 'x'), 'mixed protocol': a + frame('delta', { content: '州' }),
})) {
  test('reject ' + name, async () => {
    await assert.rejects(read(start + parts + done))
  })
}

test('reject an old execution or second start even when requestId matches', async () => {
  await assert.rejects(read(start + a + b + done, 'new'))
  await assert.rejects(read(start + start + a + b + done))
  for (const type of ['done', 'error', 'stopped']) {
    const status = type === 'error' ? 'failed' : type
    await assert.rejects(read(start + a + b + frame(type, { ...ids, executionId: 'old', replyId: 8, status })))
  }
})

function recovery(step: ToolStep) {
  return recoveryFor({ key: 'turn', answer: { id: 'a', role: 'assistant', content: '', status: 'completed', steps: [step] } })
}

test('recovery uses stable error codes before falling back to old step text', () => {
  const old = { name: 'get_weather', status: 'failed' as const, input: '杭州', output: '暂时查不到该城市的实时天气。' }
  assert.equal(recovery(old)?.action, 'weather')
  assert.equal(recovery({ ...old, output: '服务繁忙', errorCode: 'unavailable' })?.city, '杭州')
  assert.equal(recovery({ ...old, errorCode: 'blocked' }), undefined)
  assert.equal(recovery({ ...old, status: 'ok', errorCode: 'unavailable' }), undefined)
  assert.equal(recovery({ ...old, name: 'search_document', output: '重新选择', errorCode: 'empty_scope' })?.action, 'documents')
})

test('image recovery follows the saved code and supports older failures', () => {
  const question = { id: 'q', role: 'user' as const, content: '', imageId: 'photo', status: 'failed' as const }
  const old = { ...question, error: '找不到这张图片，请重新上传后发送。' }
  assert.equal(recoveryFor({ key: 'q', question: old })?.action, 'image')
  assert.equal(recoveryFor({ key: 'q', question: { ...question, errorCode: 'image_missing', error: '提示已更新' } })?.action, 'image')
})
