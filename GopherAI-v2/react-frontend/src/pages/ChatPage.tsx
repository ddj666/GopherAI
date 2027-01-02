import { App, Button, Modal } from 'antd'
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useMedia, useReducedMotion } from '../shared/hooks/useReducedMotion'
import { clearToken } from '../shared/api/credentials'
import { useDocumentAvailability } from '../features/documents/useDocumentAvailability'
import { useChatDraft } from '../features/chat/hooks/useChatDraft'
import type { ChatSearchItem } from '../features/search/api/search'
import { useChat } from '../features/chat/hooks/useChat'
import { clearPendingChatRequests } from '../features/chat/hooks/useChatSend'
import { isDraft } from '../features/sessions/useChatSessions'
import { useSessionNumbers } from '../features/sessions/useSessionNumbers'
import type { HistoryTarget } from '../features/search/historyTarget'
import { useHistoryScroll, type ReadingPoint } from '../features/chat/hooks/useHistoryScroll'
import { useAutoSync } from '../features/chat/hooks/useAutoSync'
import { SessionSidebar } from '../features/sessions/SessionSidebar'
import { ChatHeader } from '../features/chat/components/ChatHeader'
import { MessageList } from '../features/chat/components/MessageList'
import { ChatComposer } from '../features/chat/components/ChatComposer'
import { ChatToolbar } from '../features/chat/components/ChatToolbar'
import { AppProviders } from '../app/providers'
import '@fontsource/barlow-condensed/800.css'
import '@fontsource/jetbrains-mono/400.css'
import '../features/chat/chat.css'

const ChatSearch = lazy(() => import('../features/search/ChatSearch').then(m => ({ default: m.ChatSearch })))
const SessionMemories = lazy(() => import('../features/memory/SessionMemories').then(m => ({ default: m.SessionMemories })))
const HistorySearchWindow = lazy(() => import('../features/search/HistorySearchWindow').then(m => ({ default: m.HistorySearchWindow })))

export default function ChatPage() {
  return <AppProviders><ChatContent /></AppProviders>
}

function useHistoryTarget() {
  type Target = HistoryTarget & { sessionId: string; offset?: number }
  const [focused, setFocused] = useState<Target & { key: number } | null>(null)
  const navigation = useRef(0)
  function focusHistory(target: Target | null) {
    setFocused(target && { ...target, key: ++navigation.current })
  }
  return { focused, focusHistory }
}

function ChatContent() {
  const mobile = useMedia('(max-width: 860px)')
  const motion = useReducedMotion()
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const sidebarOpen = mobile ? drawer : !collapsed
  useEffect(() => {
    const media = window.matchMedia('(max-width: 860px)')
    const close = () => setDrawer(false)
    media.addEventListener('change', close)
    return () => media.removeEventListener('change', close)
  }, [])
  const navigate = useNavigate()
  const { message } = App.useApp()
  const location = useLocation()
  const welcomed = useRef(false)
  useEffect(() => {
    if (location.state?.signedIn && !welcomed.current) {
      welcomed.current = true
      void message.success('登录成功')
      void navigate(location.pathname, { replace: true, state: null })
    }
  }, [location, message, navigate])

  const [confirmingLogout, setConfirmingLogout] = useState(false)
  const [memoriesOpen, setMemoriesOpen] = useState(false)
  const [searchOpen, setSearchOpen] = useState(false)
  const searchTrigger = useRef<HTMLElement | null>(null)
  const { focused, focusHistory } = useHistoryTarget()
  const documentTrigger = useRef<HTMLButtonElement>(null)
  const imageTrigger = useRef<HTMLInputElement>(null)
  const windowPoint = useRef<(() => ReadingPoint | undefined) | null>(null)
  const chat = useChat(focused?.sessionId)
  const readingSearch = focused?.sessionId === chat.activeId ? focused : null

  function showSearch() {
    searchTrigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setSearchOpen(true)
  }

  useLayoutEffect(() => {
    if (searchOpen || !searchTrigger.current) return
    const trigger = searchTrigger.current
    searchTrigger.current = null
    // 从手机抽屉进入搜索后原按钮已隐藏，改为返回同一导航的展开按钮。
    if (trigger.isConnected && trigger !== document.body && !trigger.closest('[inert], dialog:not([open])')) {
      trigger.focus({ preventScroll: true })
    } else {
      document.querySelector<HTMLElement>('.open-sidebar, .chat-sidebar:not([inert]) .chat-search-entry')?.focus()
    }
  }, [searchOpen])

  useEffect(() => {
    function openSearch(event: KeyboardEvent) {
      if (!memoriesOpen && !searchOpen && !confirmingLogout && !document.querySelector('dialog[open]') && (event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        showSearch()
      }
    }
    window.addEventListener('keydown', openSearch)
    return () => window.removeEventListener('keydown', openSearch)
  }, [memoriesOpen, confirmingLogout, searchOpen])
  const historyScroll = useHistoryScroll(
    chat.activeId, chat.messages, chat.history?.syncVersion, chat.history?.prependVersion, chat.cachedMessages,
  )
  const { documents: library, references, updateDocuments, refreshDocuments } = useDocumentAvailability(chat.local.ready ? chat.storage.owner : undefined)
  const documents = library?.available ?? null
  useEffect(() => {
    if (chat.sendError?.kind === 'documents') refreshDocuments()
  }, [chat.sendError, refreshDocuments])
  const sending = chat.tasks.has(chat.activeId)
  const conversationBusy = Boolean(!chat.local.ready || sending || chat.history?.loading)
  const { code: sessionCode } = useSessionNumbers(chat.sessions)
  const activeName = chat.activeSession?.name?.trim()
    || (isDraft(chat.activeId) ? '新聊天' : '未命名会话')
  const loadedPages = chat.history?.pages
  const totalPages = chat.history?.totalPages

  // 完成反馈：同步成功后让 3px 荧光条穿过按钮一次。
  const [synced, setSynced] = useState('')
  const visibleSession = useRef(chat.activeId)
  const syncDoneTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(syncDoneTimer.current), [])

  useLayoutEffect(() => {
    visibleSession.current = chat.activeId
  }, [chat.activeId])

  function toggleSidebar() {
    historyScroll.beforeResize()
    if (mobile) setDrawer(value => !value)
    else {
      setCollapsed(value => !value)
      requestAnimationFrame(() => {
        document.querySelector<HTMLButtonElement>(collapsed ? '.chat-brand button' : '.open-sidebar')?.focus()
      })
    }
  }

  const autoSync = useAutoSync({
    enabled: !readingSearch && Boolean(chat.activeSession && chat.history?.initialized),
    sessionId: chat.activeSession?.sessionId,
    busy: Boolean(chat.history?.loading || chat.history?.loadingOlder) || sending,
    followsLatest: historyScroll.isFollowingLatest,
    refresh: chat.refreshLatest,
    latestLoadedAt: chat.history?.latestLoadedAt,
    cachedMessages: chat.cachedMessages,
  })

  async function syncHistory(feedback = true) {
    const session = chat.activeSession
    if (!session) return
    const ok = await chat.loadHistory(session.sessionId)
    if (!ok) return
    autoSync.clearNewer(session.sessionId)
    if (!feedback || visibleSession.current !== session.sessionId) return
    setSynced(session.sessionId)
    window.clearTimeout(syncDoneTimer.current)
    syncDoneTimer.current = window.setTimeout(() => setSynced(''), 700)
  }


  const activeId = chat.activeId
  const { range, confirmScope, resendable, expected, scopeBlocked, draftTitles, draft, streaming, setStreaming, updateDraft, selectImage, submit, invalidScope } = useChatDraft(chat, conversationBusy, documents, references)

  const statuses = { ...chat.unread }
  const temporary = { ...draftTitles }
  for (const [id, draft] of Object.entries(chat.local.drafts)) {
    if (!isDraft(id) && (draft.question || draft.image)) statuses[id] ??= '草稿'
  }
  for (const task of new Set(chat.tasks.values())) {
    statuses[task.destination] = task.stopping ? '停止中' : '执行中'
    if (isDraft(task.destination)) temporary[task.destination] = task.label
    else delete temporary[task.origin]
  }
  const rows = Object.entries(temporary).map(([sessionId, name]) => {
    statuses[sessionId] ??= '草稿'
    return { sessionId, name, createdAt: '', updatedAt: '' }
  })

  function changeImage(image?: File) {
    selectImage(image)
    if (chat.sendError?.kind === 'upload' || chat.sendError?.kind === 'image') chat.clearError(activeId)
  }

  function rememberReading() {
    if (!readingSearch) historyScroll.rememberBeforeSwitch()
    else if (readingSearch.offset !== undefined) historyScroll.rememberWindow(windowPoint.current?.() ?? {
      messageId: readingSearch.messageId, offset: readingSearch.offset,
    })
  }

  function openSearchResult(item: ChatSearchItem) {
    rememberReading()
    searchTrigger.current = null
    setSearchOpen(false)
    focusHistory(item.messageId === undefined ? null : {
      sessionId: item.sessionId, messageId: item.messageId, turnId: item.turnId, role: item.role,
    })
    chat.markRead(item.sessionId)
    chat.openSession(item.sessionId, {
      sessionId: item.sessionId, name: item.sessionTitle,
      createdAt: item.sessionCreatedAt, updatedAt: item.sessionUpdatedAt,
    })
  }

  function openMemorySource(messageId: number) {
    rememberReading()
    setMemoriesOpen(false)
    focusHistory({ sessionId: activeId, messageId })
  }

  function openConversation(id: string) {
    rememberReading()
    const point = historyScroll.resumePoint(id)
    focusHistory(point ? { sessionId: id, ...point } : null)
    chat.markRead(id)
    if (id !== activeId) chat.openSession(id)
  }

  function startNewConversation() {
    rememberReading()
    focusHistory(null)
    chat.newSession()
  }

  function returnToLatest() {
    focusHistory(null)
    historyScroll.scrollToLatest()
    if (!sending) void syncHistory(false)
  }

  function logout() {
    clearPendingChatRequests()
    clearToken()
    void message.success('退出登录成功')
    void navigate('/login', { replace: true })
  }

  return (
    <div className={sidebarOpen ? 'chat-page' : 'chat-page is-collapsed'}>
      <SessionSidebar
        mobile={mobile} open={sidebarOpen} statuses={statuses} onCollapse={toggleSidebar} motion={motion}
        activeId={activeId} activeSession={chat.activeSession}
        sessions={[...rows, ...chat.sessions]} sessionCode={sessionCode} sessionError={chat.sessionError}
        loadingSessions={chat.loadingSessions} loadingMoreSessions={chat.loadingMoreSessions}
        refreshingSessions={chat.refreshingSessions} hasMoreSessions={chat.hasMoreSessions}
        loadMoreSessions={chat.loadMoreSessions} refreshSessions={chat.refreshSessions}
        onNew={startNewConversation} onOpen={openConversation}
        onSearch={showSearch} onLogout={() => setConfirmingLogout(true)}
      />
      <main className="chat-main">
        <ChatHeader key={activeId} sidebarOpen={sidebarOpen} mobile={mobile} onExpand={toggleSidebar}
          activeId={activeId} activeName={activeName} sessionId={chat.activeSession?.sessionId}
          sessionCode={sessionCode(activeId)} loadedPages={loadedPages} totalPages={totalPages}
          loading={Boolean(chat.history?.loading)} sending={sending} syncDone={synced === activeId}
          onLatest={!readingSearch && historyScroll.awayFromBottom ? historyScroll.scrollToLatest : undefined}
          syncFailed={!readingSearch && autoSync.syncFailed} newerAvailable={!readingSearch && autoSync.newerAvailable} onSync={readingSearch ? returnToLatest : () => void syncHistory()}
          onMemories={() => setMemoriesOpen(true)} onRename={chat.renameSession}
        />
        <div className="chat-transcript-stack">
          <MessageList
            activeId={activeId} messages={chat.messages} history={chat.history} historyScroll={historyScroll}
            documents={references} hidden={Boolean(readingSearch)}
            live={sending && !chat.sendError && !readingSearch} busy={conversationBusy} onLoadOlder={(capture) => void chat.loadOlder(capture)}
            onRetry={(question, action, city) => {
              if (action === 'check') {
                if (question.requestId) chat.checkResult(question.requestId)
              } else if (action === 'newSession') startNewConversation()
              else if (action === 'documents' || (scopeBlocked && (action === 'weather' || question.status === 'unsaved'))) {
                documentTrigger.current?.click()
              } else if (action === 'image') {
                if (!draft.question) updateDraft({ question: question.content })
                imageTrigger.current?.click()
              } else if (action === 'weather') {
                historyScroll.scrollToLatest()
                void chat.send('请查询' + city + '的实时天气', streaming, undefined, undefined, undefined, expected)
              } else void chat.retry(question, streaming, expected)
            }}
          />
          {readingSearch && (
            <Suspense fallback={<span role="status">正在加载…</span>}>
              <HistorySearchWindow key={readingSearch.key} sessionId={readingSearch.sessionId}
                target={readingSearch} offset={readingSearch.offset} pointRef={windowPoint}
                documents={references} onLatest={returnToLatest} />
            </Suspense>
          )}
        </div>
        <ChatComposer
          question={draft.question} image={draft.image} blocked={scopeBlocked || invalidScope || Boolean(draft.attachmentId && !draft.image)} busy={conversationBusy}
          canStop={sending && chat.canStop} stopping={chat.stopping} onStop={chat.stop}
          onQuestionChange={(question) => updateDraft({ question })}
          onImageChange={changeImage} onSubmit={(question) => {
            if (readingSearch && !conversationBusy && question.trim()) {
              focusHistory(null)
              historyScroll.scrollToLatest()
            }
            submit(question)
          }}
          notice={<>
            {chat.paused.length > 0 && <div className="chat-recovery" role="status">
              {chat.paused.length} 条消息的发送结果待确认。
              <Button size="small" onClick={() => chat.paused.forEach(chat.checkResult)}>检查结果</Button>
            </div>}
            {chat.local.notice && <div className="chat-recovery" role="status">{chat.local.notice}</div>}
            {draft.attachmentId && !draft.image && <div className="chat-recovery" role="status">
              {draft.imageState === 'loading' ? '正在恢复图片…' : <>
                图片无法恢复，请重新选择或移除图片。
                {draft.imageState === 'error' && <Button size="small" disabled={conversationBusy}
                  onClick={() => void chat.storage.restoreImage(activeId, true)}>重新加载</Button>}
                <Button size="small" disabled={conversationBusy} onClick={() => imageTrigger.current?.click()}>重新选择</Button>
                <Button size="small" disabled={conversationBusy} onClick={() => changeImage()}>移除图片</Button>
              </>}
            </div>}
            {(range.error || range.stale) && chat.sendError?.kind !== 'scope' && (
              <div className="chat-recovery" role="status">
                {range.error ? '无法读取资料范围。' : draft.scopeSnapshot ? '资料范围已变化，请核对后发送。' : '请先核对这份草稿的资料范围。'}
                <Button size="small" onClick={() => documentTrigger.current?.click()}>核对资料</Button>
              </div>
            )}
            {invalidScope && chat.sendError?.kind !== 'documents' && <div className="chat-recovery" role="status">{draft.scopeState === 'needsSelection' ? '独立副本需要重新选择资料范围。' : '草稿中的资料已失效，请重新选择资料。'}</div>}
            {resendable && !invalidScope && !scopeBlocked && !sending && (
              <div className="chat-recovery" role="status">暂未查到原请求。再次发送会沿用原编号。</div>
            )}
            {chat.sendError && !(resendable && chat.sendError.kind === 'uncertain') &&
              <div className="chat-recovery" role="status">
              {chat.sendError.text}
              {chat.sendError.kind === 'upload' && draft.image && (
                <Button size="small" disabled={conversationBusy || !draft.question.trim()}
                  onClick={() => submit(draft.question)}>重新上传并发送</Button>
              )}
              {chat.sendError.kind === 'image' && (
                <Button size="small" onClick={() => imageTrigger.current?.click()}>重新上传</Button>
              )}
              {(chat.sendError.kind === 'documents' || chat.sendError.kind === 'scope') && (
                <Button size="small" onClick={() => documentTrigger.current?.click()}>重新选择资料</Button>
              )}
            </div>}
          </>}
          toolbar={<ChatToolbar
            documentTrigger={documentTrigger} imageTrigger={imageTrigger}
            sessionScope={range.scope} editingScope={range.stale ? draft.scopeSnapshot : undefined} onSaved={value => {
              confirmScope(value)
              if (chat.sendError?.kind === 'scope' || chat.sendError?.kind === 'documents') chat.clearError(activeId)
            }}
            activeId={activeId} draftScope={draft.documentScope} image={draft.image}
            busy={conversationBusy} streaming={streaming} onStreamingChange={setStreaming}
            onScopeChange={(documentScope) => {
              updateDraft({ documentScope })
              if (chat.sendError?.kind === 'documents') chat.clearError(activeId)
            }}
            onDocumentsChange={observed => {
              if (!observed) updateDocuments()
              else if (!documents || observed.size !== documents.size || [...observed].some(id => !documents.has(id)) ||
                range.scope?.documents.some(doc => doc.available && !observed.has(doc.id))) {
                // The panel may have started loading before another tab changed the library.
                refreshDocuments()
              }
            }} onImageChange={changeImage}
          />}
        />
      </main>
      {memoriesOpen && chat.activeSession && (
        <Suspense fallback={<span role="status">正在加载…</span>}>
          <SessionMemories key={activeId} sessionId={activeId}
            onClose={() => setMemoriesOpen(false)} onSource={openMemorySource} />
        </Suspense>
      )}
      {searchOpen && (
        <Suspense fallback={<span role="status">正在打开搜索…</span>}>
          <ChatSearch open onClose={() => setSearchOpen(false)} onChoose={openSearchResult} />
        </Suspense>
      )}
      <Modal
        title="退出登录"
        open={confirmingLogout}
        okText="确定"
        cancelText="取消"
        transitionName=""
        maskTransitionName=""
        onOk={logout}
        onCancel={() => setConfirmingLogout(false)}
      >
        <p>退出后会清除本账号在此浏览器中的草稿和待发送图片。已保存的对话不受影响。</p>
      </Modal>
    </div>
  )
}
