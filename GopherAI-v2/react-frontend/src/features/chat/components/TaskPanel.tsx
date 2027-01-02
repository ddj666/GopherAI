import { memo, useId, useMemo, useState } from 'react'
import type { TaskPlan, ToolStep } from '../api/chat'
import { AppIcon } from '../../../shared/ui/AppIcon'
import { StatusMark } from '../../../shared/ui/StatusMark'
import { count, planLabel, taskLabel } from '../utils/taskPresentation'
import { buildTaskGraph } from '../utils/taskGraph'
import { TaskGraph } from './TaskGraph'
import { ToolSteps } from './ToolSteps'
import './taskPanel.css'

interface Props {
  plan?: TaskPlan
  steps: ToolStep[]
  live: boolean
}

export function TaskPanel({ plan, steps, live }: Props) {
  const id = useId()
  const [showPlan, setShowPlan] = useState<boolean>()
  const [showSteps, setShowSteps] = useState<boolean>()
  if (!plan && !steps.length) return null
  const running = live && plan?.status === 'running'
  const expanded = showPlan ?? running
  const toolsOpen = showSteps ?? (live && !plan)
  const tasks = plan?.tasks ?? []
  const done = tasks.filter(t => t.status === 'completed').length
  const status = plan?.status
  const label = status === 'running' && !live ? '等待确认' : status && planLabel(status)

  return (
    <div className="chat-task-panel" data-live={live} data-running={running}>
      <div className="task-toolbar">
        {plan && <button type="button" aria-expanded={expanded} aria-controls={id}
          onClick={() => setShowPlan(!expanded)}>
          <span className="task-segments" aria-hidden="true">
            {tasks.map((t, i) => <i key={i} data-state={t.status} />)}
          </span>
          任务进度 <code>{count(done)} / {count(tasks.length)}</code><AppIcon name="down" size={14} />
        </button>}
        {steps.length > 0 && <button type="button" aria-expanded={toolsOpen} aria-controls={id + '-tools'}
          onClick={() => setShowSteps(!toolsOpen)}>
          <AppIcon name="graph" size={16} />工具步骤 <code>{count(steps.length)}</code><AppIcon name="down" size={14} />
        </button>}
        {plan && <span className="task-summary" data-state={status} role={live ? undefined : "status"}>
          <StatusMark state={plan.status} />{label}
        </span>}
      </div>
      {plan && <div id={id} hidden={!expanded}>
        {expanded && <PlanDetails tasks={tasks} />}
      </div>}
      {steps.length > 0 && <div id={id + '-tools'} hidden={!toolsOpen}>
        <ToolSteps steps={steps} live={live} />
      </div>}
    </div>
  )
}

const PlanDetails = memo(function PlanDetails({ tasks }: { tasks: TaskPlan['tasks'] }) {
  // 进度快照会创建新任务对象。仅前置关系或顺序变化才重新排布节点。
  const topology = JSON.stringify(tasks.map(({ id, dependsOn }) => ({ id, dependsOn })))
  const layout = useMemo(() => buildTaskGraph(JSON.parse(topology)), [topology])
  return <>
    <TaskGraph tasks={tasks} layout={layout} />
    <ol className="task-list" aria-label="任务进度">
      {tasks.map((t, i) => (
        <li key={t.id + ':' + i} data-state={t.status}>
          <code>{count(i + 1)}</code>
          <div>{t.name}
            <small>
              {!('fallback' in layout) && !!t.dependsOn?.length &&
                '依赖 ' + t.dependsOn.map(id => count(tasks.findIndex(parent => parent.id === id) + 1)).join('、') + ' '}
              {typeof t.attempts === 'number' && t.attempts > 1 && '尝试 ' + t.attempts + ' 次 '}
              {typeof t.durationMs === 'number' && t.durationMs >= 0 && t.durationMs + ' ms '}
              {t.sourceIds?.join('、')}
            </small>
          </div>
          <span className="task-state"><StatusMark state={t.status} />{taskLabel(t.status)}</span>
        </li>
      ))}
    </ol>
  </>
})
