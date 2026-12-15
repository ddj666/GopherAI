import { Bubble } from '@ant-design/x'
import { Alert, Button } from 'antd'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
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
  documents: Set<string> | null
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
  // 更早消息插入：翻页时记下当时的轮子，翻完再对比出新插入的轮。
  // 记录按会话分开：翻页期间切了会话就不能把别的会话的轮标成插入。
  const [inserted, setInserted] = useState<{ sessionId: string; keys: Set<string> }>()
  const baselineTurns = useRef<{ sessionId: string; keys: Set<string> }>({ sessionId: '', keys: new Set() })
  const lastPrepend = useRef(0)

  function loadOlderMessages() {
    baselineTurns.current = { sessionId: activeId, keys: new Set(turns.map((turn) => turn.key)) }
    onLoadOlder(historyScroll.captureBeforePrepend)
  }

  useEffect(() => {
    const sessionId = activeId
    const version = history?.prependVersion
    if (version === undefined) return
    if (lastPrepend.current >= version) return
    lastPrepend.current = version
    // 翻页期间切走了会话：这次插入不标，等用户切回来时也不重放。
    if (baselineTurns.current.sessionId !== sessionId) return
    const added = turns.filter((turn) => !baselineTurns.current.keys.has(turn.key)).map((turn) => turn.key)
    baselineTurns.current = { sessionId, keys: new Set(turns.map((turn) => turn.key)) }
    if (added.length) setInserted({ sessionId, keys: new Set(added) })
  }, [history?.prependVersion, activeId, turns])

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
              onClick={loadOlderMessages}>
              {history.loadingOlder ? '加载中…' : '加载更早消息'}
            </Button>
            {history.olderError && <p className="chat-empty" aria-live="polite">{history.olderError}</p>}
          </div>
        )}
        {!history?.loading && messages.length === 0 && (
          <div className="chat-empty-main">
            <h2 className="chat-empty-title">从一句话开始</h2>
            <p className="chat-empty">也可以先选择资料，或上传一张图片。</p>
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
                  inserted={inserted?.sessionId === activeId && inserted.keys.has(turn.key)}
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
