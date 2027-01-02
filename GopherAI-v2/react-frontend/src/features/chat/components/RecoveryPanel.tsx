import { Button } from 'antd'
import { recoveryActionsFor, type RecoveryHandler } from '../utils/recovery'
import type { Turn } from '../utils/chatMessages'
import { ChatProgress } from './ChatProgress'

interface Props {
  turn: Turn
  live: boolean
  busy: boolean
  onRetry?: RecoveryHandler
}

export function RecoveryPanel({ turn, live, busy, onRetry }: Props) {
  const { question, answer } = turn
  const actions = recoveryActionsFor(turn)
  if (!turn.requestId || (!live && !actions.length)) return null
  if (live) {
    if (answer?.content && answer.progress?.phase !== 'reviewing' && answer.progress?.phase !== 'verifying') return null
    return <div className="turn-status is-live"><ChatProgress key={answer?.executionId ?? turn.requestId}
      progress={answer?.progress} steps={answer?.activeSteps} /></div>
  }
  return <>{actions.map(({ action, city, text, label }) => (
    <div className="turn-status is-warn" key={action ? action + ':' + (city ?? '') : 'notice'}>
      <p className="turn-status-text" role="status">{text}</p>
      {question && onRetry && action && (
        <Button htmlType="button" size="small" danger={question.status === 'failed'} disabled={busy}
          onClick={() => onRetry(question, action, city)}>
          {label}
        </Button>
      )}
    </div>
  ))}</>
}
