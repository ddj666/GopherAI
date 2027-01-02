import type { ReferenceChecks } from '../../documents/useDocumentAvailability'
import { Bubble } from '@ant-design/x'
import { Alert, Button } from 'antd'
import { useCallback, useLayoutEffect, useMemo, useRef } from 'react'
import { groupTurns, type ChatMessage } from '../utils/chatMessages'
import type { useChat } from '../hooks/useChat'
import type { useHistoryScroll } from '../hooks/useHistoryScroll'
import type { RecoveryHandler } from '../utils/recovery'
import { TurnUnit } from './TurnUnit'

interface Props {
  activeId: string
  messages: ChatMessage[]
  history: ReturnType<typeof useChat>['history']
  historyScroll: ReturnType<typeof useHistoryScroll>
  documents: ReferenceChecks
  hidden: boolean
  live: boolean
  busy: boolean
  onLoadOlder: (beforeInsert: () => void) => void
  onRetry: RecoveryHandler
}

export function MessageList({
  activeId, messages, history, historyScroll, documents, hidden, live, busy, onLoadOlder, onRetry,
}: Props) {
  const turns = useMemo(() => groupTurns(messages), [messages])
  const retry = useRef(onRetry)
  useLayoutEffect(() => { retry.current = onRetry }, [onRetry])
  const handleRetry = useCallback<RecoveryHandler>((...args) => retry.current(...args), [])

  return (
    <section style={hidden ? { visibility: 'hidden' } : undefined} inert={Boolean(hidden)}
      ref={historyScroll.viewport} className="chat-transcript" aria-label="聊天记录" tabIndex={0}
      aria-busy={history?.loading} onScroll={historyScroll.rememberScroll}
      onWheel={historyScroll.stopRestoring} onTouchMove={historyScroll.stopRestoring}
      onKeyDown={(event) => {
        if (['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(event.key)) {
          historyScroll.stopRestoring()
        }
      }}>
      <div ref={historyScroll.content} className="chat-transcript-content">
        {history?.error && <Alert type="error" title={history.error} />}
        {history?.loading && <p className="chat-empty" role="status">正在加载历史消息…</p>}
        {history?.nextBefore && (
          <div className="chat-history-pagination">
            <Button htmlType="button" aria-busy={history.loadingOlder}
              disabled={history.loadingOlder || history.loading}
              onClick={() => onLoadOlder(historyScroll.captureBeforePrepend)}>
              {history.loadingOlder ? '加载中…' : '加载更早消息'}
            </Button>
            {history.olderError && <p className="chat-empty" aria-live="polite">{history.olderError}</p>}
          </div>
        )}
        {!history?.loading && !history?.error && messages.length === 0 && (
          <div className="chat-empty-main">
            <span className="start-symbol" aria-hidden="true"><i /><i /><i /></span>
            <h2 className="chat-empty-title">有什么想聊的？</h2>
            <p className="chat-empty">直接提问，或添加资料和图片。</p>
          </div>
        )}
        {turns.length > 0 && (
          <Bubble.List
            key={activeId}
            autoScroll={false}
            className="chat-bubbles"
            classNames={{ scroll: 'chat-bubbles-scroll' }}
            items={turns.map((turn) => ({
              key: turn.key,
              role: 'assistant',
              content: '',
              contentRender: () => (
                <TurnUnit
                  turn={turn}
                  live={live}
                  busy={busy}
                  documents={documents}
                  onRetry={handleRetry}
                />
              ),
            }))}
          />
        )}
      </div>
      <div ref={historyScroll.tail} aria-hidden="true" style={{ height: 1 }} />
    </section>
  )
}
