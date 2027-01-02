import { AppIcon } from '../../shared/ui/AppIcon'
import { BrandMark } from '../../shared/ui/BrandMark'
import type { useReducedMotion } from '../../shared/hooks/useReducedMotion'
import { Alert, Button } from 'antd'
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import type { ChatSession } from './api/sessions'


function sessionDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return String(date.getMonth() + 1).padStart(2, '0') + '-' + String(date.getDate()).padStart(2, '0')
}

interface Props {
  activeId: string
  open: boolean
  mobile: boolean
  statuses: Record<string, string>
  onCollapse: () => void
  motion: ReturnType<typeof useReducedMotion>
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
  activeId, open, mobile, statuses, onCollapse, motion, activeSession, sessions, sessionCode, sessionError, loadingSessions,
  loadingMoreSessions, refreshingSessions, hasMoreSessions, loadMoreSessions, refreshSessions,
  onNew, onOpen, onSearch, onLogout,
}: Props) {

  const dialog = useRef<HTMLDialogElement>(null)
  const [entering, setEntering] = useState(true)
  useLayoutEffect(() => {
    const element = dialog.current
    if (!element) return
    if (open && !element.open) element.showModal()
    if (!open && element.open) element.close()
  }, [mobile, open])
  const ready = sessions.length > 0 && open
  useEffect(() => {
    if (!entering || !ready) return
    const timer = window.setTimeout(() => setEntering(false), 1000)
    return () => window.clearTimeout(timer)
  }, [entering, ready])
  const rows = activeSession && !sessions.some(row => row.sessionId === activeId)
    ? [activeSession, ...sessions] : sessions
  const stagger = Math.min(38, Math.floor(680 / Math.max(1, rows.length - 1)))

  function navigate(action: () => void) {
    if (mobile) onCollapse()
    action()
  }

  const content = (
    <aside aria-label="会话列表" className="chat-sidebar" inert={!open}>
      <div className="chat-brand">
        <BrandMark />
        <button className="icon-button" aria-label={mobile ? '关闭会话列表' : '收起侧栏'} onClick={onCollapse}>
          <AppIcon name={mobile ? 'close' : 'menu'} />
        </button>
      </div>
      <button className="chat-new-session" onClick={() => navigate(onNew)}>
        <AppIcon name="add" />新建对话
      </button>
      <button className="chat-search-entry" aria-label="搜索聊天记录" onClick={() => navigate(onSearch)}>
        <AppIcon name="search" />搜索对话<kbd>Ctrl K</kbd>
      </button>
      <div className="chat-section">最近会话<span>{!hasMoreSessions && !loadingSessions && !sessionError ? sessions.length : ''}</span></div>
      {sessionError && <Alert type="error" title={sessionError} />}
      {loadingSessions && <p className="chat-empty" role="status">正在加载会话…</p>}
      <ul aria-label="会话" className={entering ? 'chat-session-list is-entering' : 'chat-session-list'}>
        {rows.map(({ sessionId, name, createdAt }, index) => (
          <li key={sessionId} style={{ '--delay': index * stagger + 'ms' } as CSSProperties}>
            <button type="button" className="chat-session-row" aria-current={sessionId === activeId || undefined}
              onClick={() => navigate(() => onOpen(sessionId))}>
              <span className="chat-session-number">
                {sessionCode(sessionId)}
                {statuses[sessionId] ? <strong>{statuses[sessionId]}</strong> : <time>{sessionDate(createdAt)}</time>}
              </span>
              <span className="chat-session-name" title={name || '未命名会话'}>{name || '未命名会话'}</span>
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
      {!loadingSessions && !sessionError && rows.length === 0 && (
        <p className="chat-empty">暂无已保存的会话</p>
      )}

      <div className="chat-sidebar-footer">
        <button onClick={() => navigate(onLogout)}><AppIcon name="exit" />退出登录</button>
        <button aria-label="减少动效" aria-pressed={motion.reduced} disabled={motion.system}
          title={motion.system ? '已跟随系统减少动效' : '减少动效'} onClick={motion.toggle}>
          <AppIcon name="motion" />减少动效
        </button>
      </div>
    </aside>
  )
  return mobile ? (
    <dialog className="session-drawer" ref={dialog} aria-label="会话导航"
      onCancel={event => { event.preventDefault(); onCollapse() }}
      onClick={event => { if (event.target === event.currentTarget) onCollapse() }}>
      {content}
    </dialog>
  ) : content
}
