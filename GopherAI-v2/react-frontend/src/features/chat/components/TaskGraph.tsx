import { useId } from 'react'
import type { TaskPlan } from '../api/chat'
import type { Layout } from '../utils/taskGraph'

export function TaskGraph({ tasks, layout }: { tasks: TaskPlan['tasks']; layout: Layout }) {
  const marker = useId()
  if ('fallback' in layout) return null

  return <div className="task-graph" aria-hidden="true">
    <svg viewBox={'0 0 ' + layout.width + ' ' + layout.height} width={layout.width}>
      <defs>
        <marker id={marker} orient="auto" refX="5" refY="4" markerWidth="7" markerHeight="8" markerUnits="userSpaceOnUse">
          <path fill="var(--ink-2)" d="M0 0 6 4 0 8Z" />
        </marker>
      </defs>
      {layout.edges.map(({ target, path }, i) =>
        <path key={i} className="task-edge" data-state={tasks[target].status} d={path} markerEnd={'url(#' + marker + ')'} />)}
      {layout.nodes.map(({ index, x, y }) => {
        const task = tasks[index]
        const letters = Array.from(task.name)
        return <g key={task.id} data-state={task.status} transform={'translate(' + (x - 72) + ' ' + (y - 20) + ')'}>
          <path className="task-shape" d="M0 0H132L144 12V40H0Z" />
          <text x="10" y="25" className="task-index">{String(index + 1).padStart(2, '0')}</text>
          <text x="36" y="25">{letters.length > 7 ? letters.slice(0, 6).join('') + '…' : task.name}</text>
        </g>
      })}
    </svg>
  </div>
}
