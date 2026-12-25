import type { ChatProgressState, ChatResult, ToolStep } from './chat'

type ChatStreamEvent =
  | { type: 'start'; result: ChatResult }
  | { type: 'delta'; content: string }
  | { type: 'step'; step: ToolStep }
  | { type: 'progress'; progress: ChatProgressState }

export type ChatStreamHandler = (event: ChatStreamEvent) => void

export async function readChatStream(
  body: ReadableStream<Uint8Array>, requestId: string, onEvent: ChatStreamHandler, expectedExecutionId?: string,
): Promise<ChatResult> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  const chunks: string[] = []
  let buffer = ''
  let start: ChatResult | undefined
  let numbered: boolean | undefined
  let incomplete = false

  function sameExecution(result: Pick<ChatResult, 'sessionId' | 'requestId' | 'executionId'>) {
    return start && result.requestId === requestId && result.sessionId === start.sessionId &&
      result.executionId === start.executionId
  }

  function consume(frame: string): ChatResult | undefined {
    const lines = frame.split(/\r?\n/)
    const event = lines.find((line) => line.startsWith('event:'))?.slice(6).trim()
    const data = lines.filter((line) => line.startsWith('data:'))
      .map((line) => line.slice(5).replace(/^ /, '')).join('\n')
    if (!event || !data) return

    switch (event) {
      case 'start': {
        const result = JSON.parse(data) as ChatResult
        if (start || result.requestId !== requestId || !result.sessionId ||
            (expectedExecutionId && result.executionId !== expectedExecutionId)) {
          throw new Error('收到的回复执行编号有误')
        }
        start = result
        onEvent({ type: 'start', result })
        return
      }
      case 'delta': {
        const { content, sequence } = JSON.parse(data) as { content: string; sequence?: number }
        if (!start || typeof content !== 'string') throw new Error('收到的回复片段有误')
        // Wait for the committed result before recovering. Canceling the reader here
        // would also cancel a server request that is still generating.
        numbered ??= sequence !== undefined
        if (incomplete || numbered !== (sequence !== undefined) || (numbered && sequence !== chunks.length + 1)) {
          incomplete = true
          return
        }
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
        const result = JSON.parse(data) as Pick<ChatResult, 'requestId' | 'sessionId' | 'sessionTitle' | 'sessionUpdatedAt' | 'replyId' | 'sources' | 'citations' | 'steps' | 'taskPlan' | 'executionId'> & {
          deltaCount?: number; contentBytes?: number
        }
        if (!start || !sameExecution(result) || !result.replyId) {
          throw new Error('回复的保存状态待确认')
        }
        const content = chunks.join('')
        const checked = numbered || result.deltaCount !== undefined || result.contentBytes !== undefined
        if (incomplete || (checked && (numbered === false || result.deltaCount !== chunks.length ||
            result.contentBytes !== new TextEncoder().encode(content).length))) {
          throw new Error('回复内容不完整，请检查发送结果')
        }
        return { ...start, ...result, status: 'completed', Information: content }
      }
      case 'stopped': {
        const result = JSON.parse(data) as ChatResult
        if (!sameExecution(result) || result.status !== 'stopped') throw new Error('停止状态待确认')
        return result
      }
      case 'error': {
        const result = JSON.parse(data) as ChatResult
        if (!sameExecution(result) || result.status !== 'failed') throw new Error('回复状态待确认')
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
