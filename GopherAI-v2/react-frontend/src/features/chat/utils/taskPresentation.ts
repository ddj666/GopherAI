const labels = new Map(Object.entries({
  pending: '等待中', ready: '待执行', running: '执行中', retrying: '正在重试',
  blocked: '缺少依据', completed: '已完成', failed: '未完成', canceled: '已停止',
  partial: '部分信息未确认',
}))

export function taskLabel(status: string) {
  return labels.get(status) ?? '状态待确认'
}

export function planLabel(status: string) {
  return status === 'failed' ? '执行失败' : taskLabel(status)
}

export function count(n: number) {
  return String(n).padStart(2, '0')
}
