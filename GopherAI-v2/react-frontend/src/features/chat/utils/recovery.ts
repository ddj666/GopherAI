import { weatherRecovery } from './weatherRecovery.ts'
import type { ChatMessage, Turn } from './chatMessages'

export type RecoveryAction = 'retry' | 'check' | 'weather' | 'documents' | 'image' | 'newSession'
export type RecoveryHandler = (message: ChatMessage, action: RecoveryAction, city?: string) => void

export interface Recovery {
  text: string
  action?: RecoveryAction
  label?: string
  city?: string
}

function turnRecovery({ question, answer }: Turn): Recovery | undefined {
  const status = question?.status ?? answer?.status
  if (status === 'stopped') return { text: '已停止生成', action: 'retry', label: '重新生成' }
  if (status === 'unknown' || status === 'processing') {
    return { text: '发送结果待确认，请检查发送结果。', action: 'check', label: '检查发送结果' }
  }
  if (status === 'failed' || status === 'unsaved') {
    if (question?.errorCode === 'image_missing' ||
        (question?.errorCode === undefined && question?.error === '找不到这张图片，请重新上传后发送。')) {
      return { text: '原图片已失效，请重新上传后发送。', action: 'image', label: '重新上传' }
    }
    if (status === 'failed') {
      const code = question?.errorCode ?? answer?.errorCode
      if (code === 'model_auth_failed') return { text: '模型服务授权异常，请联系管理员。' }
      if (code === 'model_quota_exceeded') return { text: '模型服务额度不足，请联系管理员。' }
      if (code === 'budget_exceeded') {
        return { text: '当前对话内容过长，请缩短问题或新建会话。', action: 'newSession', label: '新建会话' }
      }
      const reasons = new Map([
        ['model_rate_limited', '当前请求较多，请稍后重试。'],
        ['model_unavailable', '模型服务暂时不可用，请稍后重试。'],
        ['generation_interrupted', '回答生成中断。'], ['model_timeout', '模型响应超时。'],
        ['request_timeout', '回答生成超时。'], ['persistence_failed', '回答保存失败。'],
      ])
      return { text: reasons.get(code ?? '') ?? '回答生成失败，请稍后重试。', action: 'retry', label: '重新生成' }
    }
    return { text: '服务器未保存这条消息。', action: 'retry', label: '重新发送' }
  }
  if (status !== 'completed') return
  const steps = answer?.steps ?? question?.steps ?? []
  if (steps.some((step) => step.name === 'search_document' && step.status === 'failed' &&
    (step.errorCode === undefined ? step.output === '指定的资料已不可用，请重新选择资料或改用全部资料。' : step.errorCode === 'empty_scope'))) {
    return { text: '当前资料已不可用。', action: 'documents', label: '重新选择资料' }
  }
}

export function recoveryActionsFor(turn: Turn): Recovery[] {
  const general = turnRecovery(turn)
  const actions = general ? [general] : []
  const { question, answer } = turn
  if ((question?.status ?? answer?.status) !== 'completed') return actions

  return actions.concat(weatherRecovery(turn))
}
