import test from 'node:test'
import assert from 'node:assert/strict'
import { buildTaskGraph } from '../src/features/chat/utils/taskGraph.ts'
import { taskLabel, planLabel } from '../src/features/chat/utils/taskPresentation.ts'
import { visiblePlan, groupTurns } from '../src/features/chat/utils/chatMessages.ts'

const city = { id: 'city', name: '举办城市', status: 'completed' }
const time = { id: 'time', name: '签到', status: 'running' }
const weather = { id: 'weather', name: '天气', status: 'pending', dependsOn: ['city'] }
const plan = {
  schemaVersion: 1, sequence: 3, planVersion: 1, executionId: 'E2',
  tasks: [city, time, weather], status: 'running',
}

test('仅按真实依赖连线，前置节点不要求在数组中排第一', () => {
  const layout = buildTaskGraph([weather, time, city])
  assert.ok(!('fallback' in layout))
  assert.equal(layout.edges.length, 1)
  assert.equal(layout.edges[0].target, 0)
  assert.ok(layout.nodes[2].x < layout.nodes[0].x)
  assert.equal(layout.nodes[1].x, layout.nodes[2].x)
  assert.ok(layout.nodes[1].y < layout.nodes[2].y)
})

test('分支汇合及跨层前置，状态变化不改变布局', () => {
  const join = { id: 'join', dependsOn: ['city', 'time', 'weather'] }
  const tasks = [city, time, weather, join]
  const layout = buildTaskGraph(tasks)
  assert.ok(!('fallback' in layout))
  assert.equal(layout.edges.length, 4)
  assert.deepEqual(buildTaskGraph(tasks.map(t => ({ ...t, status: 'completed' }))), layout)
})

test('八项独立任务无连线，超限与空计划降级', () => {
  const nodes = Array.from({ length: 8 }, (_, i) => ({ id: String(i) }))
  const layout = buildTaskGraph(nodes)
  assert.ok(!('fallback' in layout))
  assert.equal(layout.edges.length, 0)
  assert.equal(layout.nodes.length, 8)
  assert.deepEqual(buildTaskGraph([...nodes, city]), { fallback: 'size' })
  assert.deepEqual(buildTaskGraph([]), { fallback: 'size' })
})

test('无效图退回列表，不能画出虚假前置关系', () => {
  for (const tasks of [[city, city], [weather], [{ id: '' }], [{ id: 'a', dependsOn: ['a'] }],
    [city, { id: 'b', dependsOn: ['city', 'city'] }]]) {
    assert.deepEqual(buildTaskGraph(tasks), { fallback: 'invalid' })
  }
  assert.deepEqual(buildTaskGraph([{ id: 'city', dependsOn: ['weather'] }, weather]), { fallback: 'cycle' })
})

test('历史只读同一执行的受支持计划', () => {
  assert.equal(visiblePlan({ executionId: 'E2', taskPlan: plan }), plan)
  assert.equal(visiblePlan({ executionId: 'E1', taskPlan: plan }), undefined)
  assert.equal(visiblePlan({ executionId: 'E2', taskPlan: { ...plan, schemaVersion: 2 } }), undefined)
  assert.equal(visiblePlan({ executionId: 'E2', taskPlan: { ...plan, tasks: [] } }), undefined)
})

test('部分完成、缺少依据与未知状态分开显示', () => {
  assert.equal(planLabel('partial'), '部分信息未确认')
  assert.equal(taskLabel('blocked'), '缺少依据')
  assert.equal(taskLabel('other'), '状态待确认')
})

test('较早问题的补答按 turnId 归回原问题', () => {
  const turns = groupTurns([
    { id: '1', role: 'user', content: '前一题', turnId: 1 },
    { id: '2', role: 'user', content: '后一题', turnId: 2 },
    { id: '3', role: 'assistant', content: '补答', turnId: 1 },
  ])
  assert.equal(turns.length, 2)
  assert.equal(turns[0].answer?.content, '补答')
})
