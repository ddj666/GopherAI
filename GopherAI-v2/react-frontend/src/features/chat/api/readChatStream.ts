import type { ChatProgressState, ChatResult, ToolStep } from './chat'

type ChatStreamEvent =
  | { type: 'start'; result: ChatResult }
  | { type: 'delta'; content: string }
  | { type: 'step'; step: ToolStep }
  | { type: 'progress'; progress: ChatProgressState }

export type ChatStreamHandler = (event: ChatStreamEvent) => void

export async function readChatStream(
  body: ReadableStream<Uint8Array>, requestId: string, onEvent: ChatStreamHandler,
): Promise<ChatResult> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  const chunks: string[] = []
  let buffer = ''
  let start: ChatResult | undefined

  function consume(frame: string): ChatResult | undefined {
    const lines = frame.split(/\r?\n/)
    const event = lines.find((line) => line.startsWith('event:'))?.slice(6).trim()
    const data = lines.filter((line) => line.startsWith('data:'))
      .map((line) => line.slice(5).replace(/^ /, '')).join('\n')
    if (!event || !data) return

    switch (event) {
      case 'start': {
        const result = JSON.parse(data) as ChatResult
        if (result.requestId !== requestId || !result.sessionId) throw new Error('收到的会话编号有误')
        start = result
        onEvent({ type: 'start', result })
        return
      }
      case 'delta': {
        const { content } = JSON.parse(data) as { content: string }
        if (!start || typeof content !== 'string') throw new Error('收到的回复片段有误')
        chunks.push(content)
        onEvent({ type: 'delta', content })
        return
      }
      case 'plan':
      case 'task_update':
      case 'retry':
      case 'progress': {
        const progress = JSON.parse(data) as ChatProgressState
        if (!start || progress.requestId !== requestId || progress.status !== 'running' ||
            typeof progress.stepId !== 'string' || typeof progress.type !== 'string' ||
            typeof progress.message !== 'string') throw new Error('收到的工作进度有误')
        if (progress.executionId && progress.executionId !== start.executionId) return
        onEvent({ type: 'progress', progress })
        return
      }
      case 'step': {
        const step = JSON.parse(data) as ToolStep
        if (!start || typeof step.name !== 'string' || typeof step.input !== 'string' ||
            typeof step.output !== 'string' || (step.status !== 'ok' && step.status !== 'failed')) {
          throw new Error('收到的工具步骤有误')
        }
        onEvent({ type: 'step', step })
        return
      }
      case 'done': {
        const result = JSON.parse(data) as Pick<ChatResult, 'requestId' | 'sessionId' | 'sessionTitle' | 'sessionUpdatedAt' | 'replyId' | 'sources' | 'citations' | 'steps' | 'taskPlan' | 'executionId'>
        if (!start || result.requestId !== requestId || result.sessionId !== start.sessionId || !result.replyId) {
          throw new Error('回复的保存状态待确认')
        }
        return { ...start, ...result, status: 'completed', Information: chunks.join('') }
      }
      case 'stopped': {
        const result = JSON.parse(data) as ChatResult
        if (result.requestId !== requestId || result.status !== 'stopped') throw new Error('停止状态待确认')
        return result
      }
      case 'error': {
        const result = JSON.parse(data) as ChatResult
        if (result.requestId !== requestId || result.status !== 'failed') throw new Error('回复状态待确认')
        return result
      }
    }
  }

  try {
    for (;;) {
      const { value, done } = await reader.read()
      buffer += done ? decoder.decode() : decoder.decode(value, { stream: true })

      let separator = /\r?\n\r?\n/.exec(buffer)
      while (separator) {
        const frame = buffer.slice(0, separator.index)
        buffer = buffer.slice(separator.index + separator[0].length)
        const result = consume(frame)
        if (result) return result
        separator = /\r?\n\r?\n/.exec(buffer)
      }
      if (done) throw new Error('回复已中断，请检查发送结果')
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
