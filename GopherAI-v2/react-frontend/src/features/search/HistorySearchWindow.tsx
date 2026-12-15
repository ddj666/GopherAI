import { Alert, Button } from 'antd'
import { type RefObject, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState } from 'react'
import { getHistory } from '../chat/api/chat'
import { apiErrorMessage } from '../../shared/api/client'
import { fromHistory, groupTurns, mergeMessages, type ChatMessage } from '../chat/utils/chatMessages'
import type { ReadingPoint } from '../chat/hooks/useHistoryScroll'
import { TurnUnit } from '../chat/components/TurnUnit'

interface WindowPage {
  messages: ChatMessage[]
  nextBefore: string | null
  nextAfter: string | null
}

interface Anchor { id: string; offset: number }

function messageElements(element: HTMLElement) {
  return [...element.querySelectorAll<HTMLElement>('[data-history-message]')]
}

export function HistorySearchWindow({ sessionId, messageId, offset, pointRef, documents, onLatest }: {
  sessionId: string
  messageId: number
  offset?: number
  pointRef: RefObject<(() => ReadingPoint | undefined) | null>
  documents: Set<string> | null
  onLatest: () => void
}) {
  const [page, setPage] = useState<WindowPage>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const [highlight, setHighlight] = useState(offset === undefined)
  const viewport = useRef<HTMLElement>(null)
  const request = useRef<AbortController | null>(null)
  const anchor = useRef<Anchor | null>(null)
  const revealTarget = useRef(true)
  const highlightTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(highlightTimer.current), [])

  useEffect(() => {
    const controller = new AbortController()
    request.current = controller
    getHistory(sessionId, controller.signal, undefined, undefined, { around: messageId }).then((result) => {
      if (!controller.signal.aborted) setPage({
        messages: result.history.map(fromHistory), nextBefore: result.nextBefore, nextAfter: result.nextAfter,
      })
    }).catch((failure: unknown) => {
      if (!controller.signal.aborted) setError(apiErrorMessage(failure, '无法定位这条历史消息'))
    }).finally(() => {
      if (!controller.signal.aborted) {
        request.current = null
        setLoading(false)
      }
    })
    return () => {
      controller.abort()
      request.current?.abort()
      request.current = null
    }
  }, [messageId, sessionId, retry])

  useImperativeHandle(pointRef, () => () => {
    const element = viewport.current
    if (!element || offset === undefined || !page) return
    const top = element.getBoundingClientRect().top
    const first = messageElements(element).find((node) => node.getBoundingClientRect().bottom > top)
    const id = page.messages.find((entry) => entry.id === first?.dataset.historyMessage)?.messageId
    if (first && id !== undefined) return { messageId: id, offset: first.getBoundingClientRect().top - top }
  }, [offset, page])

  useLayoutEffect(() => {
    const element = viewport.current
    if (!element || !page) return
    if (revealTarget.current) {
      revealTarget.current = false
      const id = page.messages.find((message) => message.messageId === messageId)?.id
      const target = messageElements(element).find((item) => item.dataset.historyMessage === id)
      if (!target) return
      element.scrollTop += target.getBoundingClientRect().top - element.getBoundingClientRect().top - (offset ?? 20)
      if (offset !== undefined) return
      element.focus({ preventScroll: true })
      highlightTimer.current = window.setTimeout(() => setHighlight(false), 2400)
      return
    }
    if (anchor.current) {
      const saved = anchor.current
      anchor.current = null
      const item = messageElements(element).find((entry) => entry.dataset.historyMessage === saved.id)
      if (item) element.scrollTop += item.getBoundingClientRect().top - element.getBoundingClientRect().top - saved.offset
    }
  }, [page, messageId, offset])

  async function loadMore(direction: 'older' | 'newer') {
    const cursor = direction === 'older' ? page?.nextBefore : page?.nextAfter
    if (!cursor || request.current) return
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    setError('')
    try {
      const result = await getHistory(sessionId, controller.signal,
        direction === 'older' ? cursor : undefined,
        undefined, direction === 'newer' ? { after: cursor } : undefined)
      if (controller.signal.aborted) return
      const element = viewport.current
      if (element) {
        const bounds = element.getBoundingClientRect()
        const visible = messageElements(element).find((item) => item.getBoundingClientRect().bottom > bounds.top)
        if (visible?.dataset.historyMessage) {
          anchor.current = { id: visible.dataset.historyMessage, offset: visible.getBoundingClientRect().top - bounds.top }
        }
      }
      setPage((current) => current && ({
        messages: mergeMessages(current.messages, result.history.map(fromHistory)),
        nextBefore: direction === 'older' ? result.nextBefore : current.nextBefore,
        nextAfter: direction === 'newer' ? result.nextAfter : current.nextAfter,
      }))
    } catch (failure) {
      if (!controller.signal.aborted) setError(apiErrorMessage(failure, '加载附近消息失败，请重试'))
    } finally {
      if (!controller.signal.aborted) {
        request.current = null
        setLoading(false)
      }
    }
  }

  return (
    <div className="chat-search-window">
      <div className="chat-search-window-actions" style={offset === undefined ? undefined : { order: 1 }}>
        <span>历史消息</span>
        <Button htmlType="button" size="small" onClick={onLatest}>回到最新消息</Button>
      </div>
      <section className="chat-transcript" ref={viewport} aria-label={offset === undefined ? '搜索命中消息附近的聊天记录' : '上次阅读位置附近的聊天记录'}
        aria-busy={loading} tabIndex={0}>
        <div className="chat-transcript-content">
          {loading && !page && <p role="status">正在定位消息…</p>}
          {error && <Alert type="error" title={error} />}
          {error && !page && (
            <Button onClick={() => { setError(''); setLoading(true); setRetry((count) => count + 1) }}>重试定位</Button>
          )}
          {page?.nextBefore && (
            <div className="chat-history-pagination">
              <Button disabled={loading} onClick={() => void loadMore('older')}>加载更早消息</Button>
            </div>
          )}
          {groupTurns(page?.messages ?? []).map((turn) => (
            <TurnUnit key={turn.key} turn={turn} documents={documents} live={false} inserted={false} busy={false}
              highlightedMessage={highlight ? messageId : undefined} />
          ))}
          {page?.nextAfter && (
            <div className="chat-history-pagination">
              <Button disabled={loading} onClick={() => void loadMore('newer')}>加载更新消息</Button>
            </div>
          )}
        </div>
      </section>
    </div>
  )
}
