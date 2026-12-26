import assert from 'node:assert/strict'
import test from 'node:test'
import { planChatCache } from '../src/features/chat/utils/chatCache.ts'

test('all running sessions survive cache pressure, irrespective of visit order', () => {
  const visits = new Map(Array.from({ length: 18 }, (_, n) => [String(n), n] as const))
  const tasks = new Map([['0', true], ['1', true], ['2', true]])
  const threads = Object.fromEntries([...visits.keys()].map(id => [id, []]))
  const { forget, trim } = planChatCache(visits, '3', tasks, threads, {})
  assert.deepEqual([...forget], ['7', '6', '5', '4'])
  assert.equal(trim.size, 0)
})
