import assert from 'node:assert/strict'
import test from 'node:test'
import { taskIndex, type Task } from '../src/features/chat/utils/chatTasks.ts'

function task(origin: string, requestId = origin): Task {
  return { origin, destination: origin, requestId, label: origin, controller: new AbortController(),
    executionId: crypto.randomUUID(), stopping: false, marker: Symbol() }
}
test('parallel attempts keep separate owners across out of order binding and stale cleanup', () => {
  const index = taskIndex()
  const a = task('draft:a'), b = task('draft:b')
  assert.ok(index.start(a) && index.start(b))
  assert.ok(!index.start(task('draft:a', 'other')))
  assert.ok(!index.start(task('draft:c', a.requestId)))
  assert.ok(index.bind(b, 'B') && index.bind(a, 'A'))
  assert.ok(!index.bind(a, 'B'))
  index.release(b)
  assert.ok(index.owns(a) && !index.owns(b))
  const newer = task('B', b.requestId)
  assert.ok(index.start(newer))
  index.release(b)
  assert.equal(index.sessions.get('B'), newer)
  index.clear()
  assert.ok(a.controller.signal.aborted && newer.controller.signal.aborted)
  assert.equal(index.sessions.size, 0)
})
