import type { TaskPlan } from '../api/chat'
import './taskPanel.css'

const labels: Record<string, string> = {
  pending: '等待中', ready: '待执行', running: '执行中', retrying: '正在重试',
  blocked: '缺少依据', completed: '已完成', failed: '未完成', canceled: '已停止',
}

export function TaskPanel({ plan }: { plan?: TaskPlan }) {
  if (!plan?.tasks.length) return null
  const done = plan.tasks.filter(task => task.status === 'completed').length
  const active = plan.tasks.filter(task => ['running', 'retrying'].includes(task.status))
  const summary = active.length ? active.length + ' 项进行中' :
    plan.status === 'partial' ? '部分信息未确认' : labels[plan.status]
  return (
    <details className="chat-task-panel" open={plan.status === 'running'}>
      <summary>任务进度 {done} / {plan.tasks.length} <span>{summary}</span></summary>
      <ol>
        {plan.tasks.map(task => (
          <li key={task.id} data-state={task.status}>
            <span>{task.name}</span>
            <small>{labels[task.status] ?? '等待中'}
              {(task.attempts ?? 0) > 1 && ' · 已重试'}
              {!!task.sourceIds?.length && ' · ' + task.sourceIds.join('、')}
            </small>
          </li>
        ))}
      </ol>
    </details>
  )
}
