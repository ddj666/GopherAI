import { Button } from 'antd'
import { recoveryFor, type RecoveryHandler } from '../utils/recovery'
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
  const recovery = recoveryFor(turn)
  if (!turn.requestId || (!live && !recovery)) return null
  if (live) {
    if (answer?.content) return null
    return <div className="turn-status is-live"><ChatProgress progress={answer?.progress} /></div>
  }
  return <div className="turn-status is-warn">
    <p className="turn-status-text" role="status">{recovery?.text}</p>
    {recovery && question && onRetry && (
      <Button htmlType="button" size="small" danger={question.status === 'failed'} disabled={busy}
        onClick={() => onRetry(question, recovery.action, recovery.city)}>
        {recovery.label}
      </Button>
    )}
  </div>
}
