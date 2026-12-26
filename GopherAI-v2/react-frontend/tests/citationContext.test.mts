import assert from 'node:assert/strict'
import test from 'node:test'
import { sectionKey, uniqueOffset } from '../src/features/citations/section.ts'
test('safe numeric anchors and unambiguous excerpts only', () => {
  assert.equal(sectionKey(15), '15')
  assert.equal(sectionKey('9007199254740993'), '9007199254740993')
  for (const id of [0, 1.5, -1, Number.MAX_SAFE_INTEGER + 1, '../', null]) assert.equal(sectionKey(id), undefined)
  assert.equal(uniqueOffset('重复重复', '重复'), -1)
  assert.equal(uniqueOffset('文'.repeat(1024) + '目标', '目标'), 1024)
})
