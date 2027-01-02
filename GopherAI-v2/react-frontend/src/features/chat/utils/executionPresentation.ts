import type { ExecutionSummary } from '../api/chat'

const groupLabels = new Map([
  ['decision', '分析与决策'], ['final', '生成回答'], ['review', '复核说明'],
  ['fallback', '异常补答'], ['image', '理解图片'], ['summary', '压缩历史'],
])

export function stageLabel(stage: string) {
  return groupLabels.get(stage) ?? '模型调用'
}

export function duration(ms?: number | null) {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return '未记录'
  return ms < 1000 ? ms + ' ms' : (ms / 1000).toFixed(2) + ' s'
}

export function priceLabel(cost: ExecutionSummary['cost']) {
  if (!cost) return '未记录'
  if (cost.complete && cost.estimated === '0') return '0'
  if (!cost.currency) return '未配置'
  const prefix = cost.currency === 'CNY' ? '¥' : cost.currency + ' '
  if (cost.complete && cost.estimated != null) return prefix + cost.estimated
  if (cost.knownSubtotal != null) return '已知 ' + prefix + cost.knownSubtotal + '（不完整）'
  return '用量不完整'
}

export function cacheLabel(s: ExecutionSummary) {
  if (!s.inputTokens || s.cacheHitTokens == null || s.cacheHitTokens < 0 || s.cacheHitTokens > s.inputTokens) return '未记录'
  return (100 * s.cacheHitTokens / s.inputTokens).toFixed(1) + '%'
}

const names: Record<string, string> = {
  calculate: '计算',
  search_document: '查资料',
  get_weather: '查天气',
  expand_turn: '查看早期对话',
  describe_image: '查图片',
  search_history: '搜索早期对话',
}

export function toolLabel(name: string) {
  return Object.hasOwn(names, name) ? names[name] : '调用工具'
}

export function outcomeLabel(state?: string, outcome?: string, errorCode?: string) {
  if (state === 'ok') return outcome === 'empty' ? '未找到匹配结果' : ''
  if (state === 'timeout' || errorCode === 'timeout') return '超时'
  if (['canceled', 'cancelled', 'stopped'].includes(errorCode ?? state ?? '')) return '已停止'
  if (state === 'failed') return outcome === 'unavailable' ? '不可用' : '失败'
  return ''
}
