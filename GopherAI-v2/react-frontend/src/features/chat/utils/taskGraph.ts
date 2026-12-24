import type { TaskPlan } from '../api/chat'

type Task = TaskPlan['tasks'][number]
type Topology = Pick<Task, 'id' | 'dependsOn'>[]
interface Point { index: number; x: number; y: number }
interface Edge { target: number; path: string }
export type Layout = {
  width: number
  height: number
  nodes: Point[]
  edges: Edge[]
} | { fallback: 'size' | 'invalid' | 'cycle' }

// 只依赖 ID 和前置关系。每层按计划原序排列，横坐标反映最长依赖路径。
export function buildTaskGraph(tasks: Topology): Layout {
  if (!tasks.length || tasks.length > 8) return { fallback: 'size' }
  const ids = new Set(tasks.map(task => task.id))
  if (ids.size !== tasks.length || tasks.some(({ id, dependsOn: deps }) =>
    typeof id !== 'string' || !id.trim() || (deps !== undefined && (
      !Array.isArray(deps) || new Set(deps).size !== deps.length ||
      deps.some(parent => parent === id || !ids.has(parent))
    )))) return { fallback: 'invalid' }

  const depth = new Map<string, number>()
  while (depth.size < tasks.length) {
    const before = depth.size
    for (const { id, dependsOn = [] } of tasks) {
      if (!depth.has(id) && dependsOn.every(parent => depth.has(parent))) {
        depth.set(id, Math.max(0, ...dependsOn.map(parent => depth.get(parent)! + 1)))
      }
    }
    if (depth.size === before) return { fallback: 'cycle' }
  }
  const cols = Math.max(...depth.values()) + 1
  const rows = Array.from({ length: cols }, (_, col) => tasks.filter(t => depth.get(t.id) === col))
  const height = Math.max(...rows.map(row => row.length)) * 64 + 32
  const width = Math.max(480, cols * 204)
  const nodes = tasks.map(({ id }, index) => {
    const col = depth.get(id)!
    const row = rows[col]
    return {
      index, x: (col + .5) * width / cols,
      y: height / 2 + (row.findIndex(t => t.id === id) - (row.length - 1) / 2) * 64,
    }
  })
  const edges = tasks.flatMap(({ dependsOn = [] }, target) => dependsOn.map(id => {
    const a = nodes[tasks.findIndex(t => t.id === id)]
    const b = nodes[target]
    const x = a.x + 72
    const end = b.x - 72
    // 跨层边从节点上方绕过，避免在中间任务上穿线。
    const path = end - x > width / cols
      ? 'M' + x + ' ' + a.y + 'h10l10 -10V20l10 -10H' + (end - 30) + 'l10 10V' + (b.y - 10) + 'l10 10h10'
      : 'M' + x + ' ' + a.y + 'H' + (x + 12) + 'L' + (end - 12) + ' ' + b.y + 'H' + end
    return { target, path }
  }))
  return { width, height, nodes, edges }
}
