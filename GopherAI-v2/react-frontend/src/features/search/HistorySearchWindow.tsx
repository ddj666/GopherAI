import { isAxiosError } from 'axios'
import { fallbackQuestion, windowAction, type HistoryTarget } from './historyTarget'
import type { ReferenceChecks } from '../documents/useDocumentAvailability'
import { Alert, Button } from 'antd'
import { type RefObject, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState } from 'react'
import { getHistory } from '../chat/api/chat'
import { apiErrorMessage } from '../../shared/api/client'
import { fromHistory, groupTurns, mergeHistory, type ChatMessage } from '../chat/utils/chatMessages'
import type { ReadingPoint } from '../chat/hooks/useHistoryScroll'
import { TurnUnit } from '../chat/components/TurnUnit'

async function locate(sessionId: string, target: HistoryTarget, signal: AbortSignal) {
  let id = target.messageId
  let result
  try {
    result = await getHistory(sessionId, signal, undefined, undefined, { around: id })
  } catch (error) {
    if (signal.aborted || !isAxiosError(error)) throw error
    const question = fallbackQuestion(target, error.response?.status, error.response?.data?.errorCode)
    if (!question) throw error
    id = question
    result = await getHistory(sessionId, signal, undefined, undefined, { around: id })
  }
  const row = result.history.find(m => m.id === id)
  const fallback = id !== target.messageId
  if (!row || result.targetMessageId !== id || (fallback && (!row.is_user || row.turnId !== id))) {
    throw new Error('历史定位目标不一致')
  }
  return {
    messages: result.history.map(fromHistory), nextBefore: result.nextBefore, nextAfter: result.nextAfter,
    resolvedMessageId: id, historyVersion: result.historyVersion, fallback,
  }
}

interface WindowPage {
  resolvedMessageId: number
  historyVersion: string
  fallback: boolean
  messages: ChatMessage[]
  nextBefore: string | null
  nextAfter: string | null
}

interface Anchor { id: string; offset: number }

function visibleAnchor(element: HTMLElement | null, messages: ChatMessage[]) {
  if (!element) return
  const top = element.getBoundingClientRect().top
  const first = messageElements(element).find(node => node.getBoundingClientRect().bottom > top)
  const row = messages.find(m => m.id === first?.dataset.historyMessage)
  if (first && row?.messageId !== undefined) {
    const { id, messageId, turnId, role } = row
    return { id, messageId, turnId, role, offset: first.getBoundingClientRect().top - top }
  }
}

function messageElements(element: HTMLElement) {
  return [...element.querySelectorAll<HTMLElement>('[data-history-message]')]
}

export function HistorySearchWindow({ sessionId, target, offset, pointRef, documents, onLatest }: {
  sessionId: string
  target: HistoryTarget
  offset?: number
  pointRef: RefObject<(() => ReadingPoint | undefined) | null>
  documents: ReferenceChecks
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
    locate(sessionId, target, controller.signal).then((result) => {
      if (!controller.signal.aborted) setPage(result)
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
  }, [target, sessionId, retry])

  useImperativeHandle(pointRef, () => () => {
    const element = viewport.current
    if (!element || offset === undefined || !page) return
    return visibleAnchor(element, page.messages)
  }, [offset, page])

  useLayoutEffect(() => {
    const element = viewport.current
    if (!element || !page) return
    if (revealTarget.current) {
      revealTarget.current = false
      const id = page.messages.find((message) => message.messageId === page.resolvedMessageId)?.id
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
  }, [page, offset])

  async function loadMore(direction: 'older' | 'newer') {
    const cursor = direction === 'older' ? page?.nextBefore : page?.nextAfter
    if (!page || !cursor || request.current) return
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    setError('')
    try {
      const result = await getHistory(sessionId, controller.signal,
        direction === 'older' ? cursor : undefined,
        undefined, direction === 'newer' ? { after: cursor } : undefined)
      if (controller.signal.aborted) return
      if (page.historyVersion !== result.historyVersion) {
        // A later append need not discard an unaffected window. Validate its
        // entire range against the same version as the incoming page.
        const firstTurn = page.messages[0]?.turnId
        const lastTurn = page.messages.at(-1)?.turnId
        if (!firstTurn || !lastTurn) throw new Error('历史范围缺失')
        const check = await getHistory(sessionId, controller.signal, undefined, undefined,
          { since: page.historyVersion, firstTurn, lastTurn })
        if (controller.signal.aborted) return
        const action = windowAction(result.historyVersion, check)
        if (action === 'retry') {
          setError('历史仍在更新，请重新加载附近消息')
          return
        }
        if (action === 'relocate') {
          const saved = visibleAnchor(viewport.current, page.messages)
          const fresh = await locate(sessionId, saved ?? target, controller.signal)
          if (controller.signal.aborted) return
          const current = visibleAnchor(viewport.current, page.messages)
          if (fresh.historyVersion !== result.historyVersion || saved?.id !== current?.id) {
            setError('历史或阅读位置已变化，请重新加载附近消息')
            return
          }
          const row = fresh.messages.find(m => m.messageId === fresh.resolvedMessageId)
          if (current && row) anchor.current = { id: row.id, offset: current.offset }
          else revealTarget.current = true
          setHighlight(false)
          setPage(fresh)
          return
        }
      }
      anchor.current = visibleAnchor(viewport.current, page.messages) ?? null
      setPage((current) => current && ({
        ...current,
        historyVersion: result.historyVersion,
        messages: mergeHistory(current.messages, result.history.map(fromHistory), true, 0),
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
        <span role="status">{page?.fallback ? '原回答已不可用，已定位到对应问题' : '历史消息'}</span>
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
            <TurnUnit key={turn.key} turn={turn} documents={documents} live={false} busy={false}
              highlightedMessage={highlight ? page?.resolvedMessageId : undefined} />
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
