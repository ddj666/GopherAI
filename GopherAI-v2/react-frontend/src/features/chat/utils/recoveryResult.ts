import type { ChatResult } from '../api/chat'
import type { Task } from './chatTasks'

export const resultLabels = { completed: '已完成', stopped: '已停止', failed: '失败', processing: '执行中' }

export function belongsTo(task: Pick<Task, 'destination' | 'requestId' | 'executionId'>, result: ChatResult) {
  return task.requestId === result.requestId && task.executionId === result.executionId && task.destination === result.sessionId
}

export function isFinal(result: ChatResult) {
  return result.status === 'failed' || result.status === 'stopped' ||
    (result.status === 'completed' && Boolean(result.replyId))
}
