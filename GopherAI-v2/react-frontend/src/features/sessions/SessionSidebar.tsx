import { Alert, Button } from 'antd'
import { useEffect, useState, type CSSProperties } from 'react'
import type { ChatSession } from './api/sessions'
import { isDraft } from './useChatSessions'

function sessionDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return String(date.getMonth() + 1).padStart(2, '0') + '-' + String(date.getDate()).padStart(2, '0')
}

interface Props {
  activeId: string
  activeName: string
  activeSession?: ChatSession
  sessions: ChatSession[]
  sessionCode: (id: string) => string
  sessionError: string
  loadingSessions: boolean
  loadingMoreSessions: boolean
  refreshingSessions: boolean
  hasMoreSessions: boolean
  loadMoreSessions: () => void
  refreshSessions: (reset?: boolean) => void
  onNew: () => void
  onOpen: (id: string) => void
  onSearch: () => void
  onLogout: () => void
}

export function SessionSidebar({
  activeId, activeName, activeSession, sessions, sessionCode, sessionError, loadingSessions,
  loadingMoreSessions, refreshingSessions, hasMoreSessions, loadMoreSessions, refreshSessions,
  onNew, onOpen, onSearch, onLogout,
}: Props) {
  // 会话列表逐行亮起：错开间隔超过 6 项就缩小，保证最后一行在 1000ms 内结束。
  const sessionStagger = sessions.length > 1
    ? Math.min(38, Math.floor((1000 - 320) / (sessions.length - 1)))
    : 38
  // 入场只放一次：类名撤掉后动画不再重放，新建会话也不会让整列重闪。
  const [entering, setEntering] = useState(true)
  useEffect(() => {
    if (!entering || sessions.length === 0) return
    const timer = window.setTimeout(() => setEntering(false), 1400)
    return () => window.clearTimeout(timer)
  }, [entering, sessions.length])

  return (
    <aside className="chat-sidebar" aria-label="会话列表">
      <div className="chat-narrow-bar">
        <select
          className="chat-narrow-select"
          aria-label="选择会话"
          value={activeId}
          onChange={(event) => onOpen(event.target.value)}
        >
          {isDraft(activeId) && <option value={activeId}>新聊天</option>}
          {activeSession && !sessions.some(({ sessionId }) => sessionId === activeId) && (
            <option value={activeId}>{activeName}</option>
          )}
          {sessions.map(({ sessionId, name, createdAt }) => (
            <option key={sessionId} value={sessionId}>
              {sessionCode(sessionId)} {sessionDate(createdAt)} {name || '未命名会话'}
            </option>
          ))}
        </select>
        <Button htmlType="button" className="chat-narrow-new" onClick={onNew}>新聊天</Button>
        <Button htmlType="button" aria-label="搜索聊天记录" onClick={onSearch}>搜索</Button>
        <Button htmlType="button" className="chat-narrow-logout" aria-label="退出登录"
          onClick={onLogout}>退出</Button>
      </div>
      <div className="chat-brand">
        <span className="chat-brand-name">GOPHERAI</span>
      </div>
      <Button htmlType="button" className="chat-new-session" onClick={onNew}>新聊天</Button>
      <Button htmlType="button" className="chat-search-entry" onClick={onSearch}>搜索聊天记录</Button>
      {sessionError && <Alert type="error" title={sessionError} />}
      {loadingSessions && <p className="chat-empty" role="status">正在加载会话…</p>}
      <ul aria-label="会话" className={entering ? 'chat-session-list is-entering' : 'chat-session-list'}>
        {sessions.map(({ sessionId, name, createdAt }, index) => (
          <li key={sessionId}>
            <button type="button" className="chat-session-row" aria-current={sessionId === activeId || undefined}
              onClick={() => onOpen(sessionId)}>
              <span className="chat-session-item"
                style={{ '--i': index, '--st': sessionStagger + 'ms' } as CSSProperties}>
                <span className="chat-session-number">{sessionCode(sessionId)} {sessionDate(createdAt)}</span>
                <span className="chat-session-name" title={name || '未命名会话'}>{name || '未命名会话'}</span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      {(hasMoreSessions || sessionError) && (
        <div className="chat-session-pagination">
          <Button htmlType="button" aria-busy={loadingMoreSessions}
            disabled={loadingMoreSessions || loadingSessions || refreshingSessions}
            onClick={() => {
              if (hasMoreSessions) void loadMoreSessions()
              else void refreshSessions(sessions.length === 0)
            }}>
            {loadingMoreSessions ? '加载中…' : hasMoreSessions ? '加载更多会话' : '重新加载会话'}
          </Button>
        </div>
      )}
      {!loadingSessions && !sessionError && sessions.length === 0 && (
        <p className="chat-empty">暂无已保存的会话</p>
      )}
      <div className="chat-sidebar-footer">
        <Button htmlType="button" onClick={onLogout}>退出登录</Button>
      </div>
    </aside>
  )
}
