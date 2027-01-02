import { AppIcon } from '../../../shared/ui/AppIcon'
import { App, Button, Input, Tooltip } from 'antd'
import { useRef, useState } from 'react'
import { apiErrorMessage } from '../../../shared/api/client'
import { isDraft } from '../../sessions/useChatSessions'

interface Props {
  activeId: string
  activeName: string
  sidebarOpen: boolean
  mobile: boolean
  onExpand: () => void
  sessionId?: string
  sessionCode: string
  loadedPages?: number
  totalPages?: number
  loading: boolean
  sending: boolean
  syncDone: boolean
  syncFailed: boolean
  newerAvailable: boolean
  onRename: (sessionId: string, title: string) => Promise<void>
  onMemories: () => void
  onSync: () => void
  onLatest?: () => void
}

export function ChatHeader({
  activeId, activeName, sidebarOpen, mobile, onExpand, sessionId, sessionCode, loadedPages, totalPages, loading, sending, syncDone,
  syncFailed, newerAvailable, onRename, onMemories, onSync, onLatest,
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
      {(mobile || !sidebarOpen) && <button className="icon-button open-sidebar"
        aria-label="展开会话列表" aria-expanded={sidebarOpen} onClick={onExpand}><AppIcon name="menu" /></button>}
      {sessionId && <span className="session-code">{sessionCode}</span>}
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
            onPressEnter={event => { if (!event.nativeEvent.isComposing && event.keyCode !== 229) void submitRename() }}
            onKeyDown={(event) => {
              if (event.key === 'Escape') cancelRename()
            }}
          />
        ) : (
          <h1 className="chat-statusbar-name">{activeName}</h1>
        )}
        {!renaming && !isDraft(activeId) && sessionId && (
          <Button type="text" className="chat-rename-button" aria-label="重命名会话" onClick={startRename}>
            <AppIcon name="edit" size={16} />
          </Button>
        )}
      </div>
      {onLatest && <button className="icon-button chat-jump-latest" title="回到最新消息" aria-label="回到最新消息" onClick={onLatest}>
        <AppIcon name="down" />
      </button>}
      {loadedPages ? <span className="chat-statusbar-meta" aria-label="已加载页数">
        {totalPages ? loadedPages + ' / ' + totalPages + ' 页' : '已加载 ' + loadedPages + ' 页'}
      </span> : null}
      {sessionId && <Button type="text" className="chat-memory-button" aria-label="会话记忆" onClick={onMemories}>
        <AppIcon name="layers" /><span>会话记忆</span>
      </Button>}
      <Tooltip title="重新同步最新消息" placement="bottom">
        <Button
          aria-label="重新同步最新消息"
          aria-busy={loading}
          className={'chat-sync-button' + (syncDone ? ' is-done' : '')}
          disabled={!sessionId || sending || loading}
          onClick={onSync}
        >
          <AppIcon name="sync" />
        </Button>
      </Tooltip>
      {(newerAvailable || syncFailed) && (
        <button type="button" className="chat-newer-hint" onClick={onSync} disabled={loading || sending}>
          {syncFailed ? '同步失败，重试' : '有新消息'}
        </button>
      )}
    </header>
  )
}
