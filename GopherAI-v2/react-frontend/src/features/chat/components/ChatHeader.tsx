import { App, Button, Input, Tooltip } from 'antd'
import { useRef, useState } from 'react'
import { apiErrorMessage } from '../../../shared/api/client'
import { isDraft } from '../../sessions/useChatSessions'

interface Props {
  activeId: string
  activeName: string
  sessionId?: string
  sessionCode: string
  loadedPages?: number
  totalPages?: number
  loading: boolean
  sending: boolean
  syncDone: boolean
  newerAvailable: boolean
  onRename: (sessionId: string, title: string) => Promise<void>
  onMemories: () => void
  onSync: () => void
}

export function ChatHeader({
  activeId, activeName, sessionId, sessionCode, loadedPages, totalPages, loading, sending, syncDone,
  newerAvailable, onRename, onMemories, onSync,
}: Props) {
  const { message } = App.useApp()
  // 手动重命名：Enter/失焦保存，Esc 取消；只有已保存会话可改。
  const [renaming, setRenaming] = useState(false)
  const [titleDraft, setTitleDraft] = useState('')
  const renameCancelled = useRef(false)
  const renameSaving = useRef(false)

  function startRename() {
    if (!sessionId || isDraft(activeId)) return
    renameCancelled.current = false
    setTitleDraft(activeName)
    setRenaming(true)
  }

  function cancelRename() {
    renameCancelled.current = true
    setRenaming(false)
  }

  async function submitRename() {
    if (!renaming || renameSaving.current) return
    if (renameCancelled.current) {
      setRenaming(false)
      return
    }
    if (!sessionId) {
      setRenaming(false)
      return
    }
    const title = titleDraft.trim()
    if (!title || title === activeName) {
      setRenaming(false)
      return
    }
    renameSaving.current = true
    try {
      await onRename(sessionId, title)
      setRenaming(false)
    } catch (failure) {
      void message.error(apiErrorMessage(failure, '重命名失败，请重试'))
    } finally {
      renameSaving.current = false
    }
  }

  return (
    <header className="chat-statusbar">
      <div className="chat-statusbar-inner">
        <div className="chat-statusbar-text">
          {renaming ? (
            <Input
              className="chat-rename-input"
              value={titleDraft}
              maxLength={40}
              autoFocus
              aria-label="会话标题"
              onChange={(event) => setTitleDraft(event.target.value)}
              onFocus={(event) => event.currentTarget.select()}
              onBlur={() => void submitRename()}
              onPressEnter={() => void submitRename()}
              onKeyDown={(event) => {
                if (event.key === 'Escape') cancelRename()
              }}
            />
          ) : (
            <h1 className="chat-statusbar-name">{activeName}</h1>
          )}
          {!renaming && !isDraft(activeId) && sessionId && (
            <Button type="text" className="chat-rename-button" aria-label="重命名会话" onClick={startRename}>
              <svg className="chat-rename-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
                <path d="M4 20h4L19 9l-4-4L4 16v4zM14 6l4 4"
                  fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="square" />
              </svg>
            </Button>
          )}
          {sessionId && (
            <Button type="text" size="small" onClick={onMemories}>会话记忆</Button>
          )}
          <span className="chat-statusbar-meta">
            {sessionCode}
            {loadedPages && totalPages ? ' 第 ' + loadedPages + ' / ' + totalPages + ' 页'
              : loadedPages ? ' 已加载 ' + loadedPages + ' 页' : ''}
          </span>
          <Tooltip title="重新同步最新消息" placement="bottom">
            <Button
              aria-label="重新同步最新消息"
              aria-busy={loading}
              className={'chat-sync-button' + (syncDone ? ' is-done' : '')}
              disabled={!sessionId || sending || loading}
              onClick={onSync}
            >
              <svg className="chat-sync-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
                <path d="M20 12a8 8 0 1 1-2.34-5.66M20 4v6h-6"
                  fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="square" />
              </svg>
            </Button>
          </Tooltip>
          {newerAvailable && (
            <button type="button" className="chat-newer-hint" onClick={onSync}>有新消息</button>
          )}
        </div>
      </div>
    </header>
  )
}
