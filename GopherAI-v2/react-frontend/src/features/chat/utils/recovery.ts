import type { ChatMessage, Turn } from './chatMessages'

export type RecoveryAction = 'retry' | 'check' | 'weather' | 'documents' | 'image'
export type RecoveryHandler = (message: ChatMessage, action: RecoveryAction, city?: string) => void

interface Recovery {
  text: string
  action: RecoveryAction
  label: string
  city?: string
}

export function recoveryFor({ question, answer }: Turn): Recovery | undefined {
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
    return status === 'failed'
      ? { text: '回答生成失败，请稍后重试。', action: 'retry', label: '重新生成' }
      : { text: '服务器未保存这条消息。', action: 'retry', label: '重新发送' }
  }
  if (status !== 'completed') return
  const steps = answer?.steps ?? question?.steps ?? []
  const weather = steps.findLast((step) => step.name === 'get_weather')
  if (weather?.status === 'failed' && weather.input &&
    (weather.errorCode === undefined ? weather.output === '暂时查不到该城市的实时天气。' : weather.errorCode === 'unavailable')) {
    return { text: '暂时无法获取天气信息。', action: 'weather', label: '重新查询', city: weather.input }
  }
  if (steps.some((step) => step.name === 'search_document' && step.status === 'failed' &&
    (step.errorCode === undefined ? step.output === '指定的资料已不可用，请重新选择资料或改用全部资料。' : step.errorCode === 'empty_scope'))) {
    return { text: '当前资料已不可用。', action: 'documents', label: '重新选择资料' }
  }
}
