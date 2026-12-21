import { App, Button, Modal } from 'antd'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { clearToken } from '../shared/api/credentials'
import { useDocumentAvailability } from '../features/documents/useDocumentAvailability'
import { useChatDraft } from '../features/chat/hooks/useChatDraft'
import type { ChatSearchItem } from '../features/search/api/search'
import { useChat } from '../features/chat/hooks/useChat'
import { clearPendingChatRequests } from '../features/chat/hooks/useChatSend'
import { isDraft } from '../features/sessions/useChatSessions'
import { useSessionNumbers } from '../features/sessions/useSessionNumbers'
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

function ChatContent() {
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
  const [focused, setFocused] = useState<{ sessionId: string; messageId: number; key: number; offset?: number } | null>(null)
  const searchNavigation = useRef(0)
  const documentTrigger = useRef<HTMLButtonElement>(null)
  const imageTrigger = useRef<HTMLInputElement>(null)
  const windowPoint = useRef<(() => ReadingPoint | undefined) | null>(null)
  const chat = useChat(focused?.sessionId)
  const readingSearch = focused?.sessionId === chat.activeId ? focused : null

  useEffect(() => {
    function openSearch(event: KeyboardEvent) {
      if (!memoriesOpen && (event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setSearchOpen(true)
      }
    }
    window.addEventListener('keydown', openSearch)
    return () => window.removeEventListener('keydown', openSearch)
  }, [memoriesOpen])
  const historyScroll = useHistoryScroll(
    chat.activeId, chat.messages, chat.history?.syncVersion, chat.history?.prependVersion, chat.cachedMessages,
  )
  const { documents, updateDocuments } = useDocumentAvailability()
  const conversationBusy = Boolean(chat.pendingId || chat.history?.loading)
  const { code: sessionCode } = useSessionNumbers(chat.sessions)
  const activeName = chat.activeSession?.name?.trim()
    || (isDraft(chat.activeId) ? '新聊天' : '未命名会话')
  const loadedPages = chat.history?.pages
  const totalPages = chat.history?.totalPages

  // 完成反馈：同步成功后让 3px 荧光条穿过按钮一次。
  const [syncDone, setSyncDone] = useState(false)
  const syncDoneTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(syncDoneTimer.current), [])

  const autoSync = useAutoSync({
    enabled: !readingSearch && Boolean(chat.activeSession && chat.history?.initialized),
    sessionId: chat.activeSession?.sessionId,
    busy: Boolean(chat.history?.loading || chat.history?.loadingOlder) || chat.pendingId === chat.activeId,
    followsLatest: historyScroll.isFollowingLatest,
    refresh: chat.refreshLatest,
    cachedMessages: chat.cachedMessages,
  })

  async function syncHistory() {
    const session = chat.activeSession
    if (!session) return
    const ok = await chat.loadHistory(session.sessionId)
    if (!ok) return
    autoSync.clearNewer(session.sessionId)
    setSyncDone(true)
    window.clearTimeout(syncDoneTimer.current)
    syncDoneTimer.current = window.setTimeout(() => setSyncDone(false), 700)
  }

  const sending = Boolean(chat.pendingId) && chat.pendingId === chat.activeId

  const activeId = chat.activeId
  const { draft, streaming, setStreaming, updateDraft, selectImage, submit } = useChatDraft(activeId, conversationBusy, chat.send)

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
    setSearchOpen(false)
    setFocused(item.messageId === undefined ? null : {
      sessionId: item.sessionId, messageId: item.messageId, key: ++searchNavigation.current,
    })
    chat.openSession(item.sessionId, {
      sessionId: item.sessionId, name: item.sessionTitle,
      createdAt: item.sessionCreatedAt, updatedAt: item.sessionUpdatedAt,
    })
  }

  function openMemorySource(messageId: number) {
    rememberReading()
    setMemoriesOpen(false)
    setFocused({ sessionId: activeId, messageId, key: ++searchNavigation.current })
  }

  function openConversation(id: string) {
    rememberReading()
    const point = historyScroll.resumePoint(id)
    setFocused(point ? { sessionId: id, ...point, key: ++searchNavigation.current } : null)
    if (id !== activeId) chat.openSession(id)
  }

  function startNewConversation() {
    rememberReading()
    setFocused(null)
    chat.newSession()
  }

  function returnToLatest() {
    setFocused(null)
    historyScroll.scrollToLatest()
    if (!sending) void syncHistory()
  }

  function logout() {
    clearPendingChatRequests()
    clearToken()
    void message.success('退出登录成功')
    void navigate('/login', { replace: true })
  }

  return (
    <div className="chat-page">
      <SessionSidebar
        activeId={activeId} activeName={activeName} activeSession={chat.activeSession}
        sessions={chat.sessions} sessionCode={sessionCode} sessionError={chat.sessionError}
        loadingSessions={chat.loadingSessions} loadingMoreSessions={chat.loadingMoreSessions}
        refreshingSessions={chat.refreshingSessions} hasMoreSessions={chat.hasMoreSessions}
        loadMoreSessions={chat.loadMoreSessions} refreshSessions={chat.refreshSessions}
        onNew={startNewConversation} onOpen={openConversation}
        onSearch={() => setSearchOpen(true)} onLogout={() => setConfirmingLogout(true)}
      />
      <main className="chat-main">
        <ChatHeader
          activeId={activeId} activeName={activeName} sessionId={chat.activeSession?.sessionId}
          sessionCode={sessionCode(activeId)} loadedPages={loadedPages} totalPages={totalPages}
          loading={Boolean(chat.history?.loading)} sending={sending} syncDone={syncDone}
          newerAvailable={autoSync.newerAvailable} onSync={readingSearch ? returnToLatest : () => void syncHistory()}
          onMemories={() => setMemoriesOpen(true)} onRename={chat.renameSession}
        />
        <div className="chat-transcript-stack">
          <MessageList
            activeId={activeId} messages={chat.messages} history={chat.history} historyScroll={historyScroll}
            documents={documents} hidden={Boolean(readingSearch)}
            live={sending} busy={conversationBusy} onLoadOlder={(capture) => void chat.loadOlder(capture)}
            onRetry={(question, action, city) => {
              if (action === 'documents') documentTrigger.current?.click()
              else if (action === 'image') {
                if (!draft.question) updateDraft({ question: question.content })
                imageTrigger.current?.click()
              } else if (action === 'weather') {
                historyScroll.scrollToLatest()
                void chat.send('请查询' + city + '的实时天气', streaming)
              } else void chat.retry(question, streaming)
            }}
          />
          {!readingSearch && historyScroll.awayFromBottom && (
            <Button className="chat-jump-latest" onClick={historyScroll.scrollToLatest}>回到最新消息</Button>
          )}
          {readingSearch && (
            <Suspense fallback={<span role="status">正在加载…</span>}>
              <HistorySearchWindow key={readingSearch.key} sessionId={readingSearch.sessionId}
                messageId={readingSearch.messageId} offset={readingSearch.offset} pointRef={windowPoint}
                documents={documents} onLatest={returnToLatest} />
            </Suspense>
          )}
        </div>
        <ChatComposer
          question={draft.question} image={draft.image} busy={conversationBusy}
          sendingElsewhere={Boolean(chat.pendingId && chat.pendingId !== activeId)}
          canStop={sending && chat.canStop} stopping={chat.stopping} onStop={chat.stop}
          onQuestionChange={(question) => updateDraft({ question })}
          onImageChange={changeImage} onSubmit={(question) => {
            if (readingSearch && !conversationBusy && question.trim()) {
              setFocused(null)
              historyScroll.scrollToLatest()
            }
            submit(question)
          }}
          toolbar={<>
            {chat.sendError && <div className="chat-recovery" role="status">
              {chat.sendError.text}
              {chat.sendError.kind === 'upload' && draft.image && (
                <Button size="small" disabled={conversationBusy || !draft.question.trim()}
                  onClick={() => submit(draft.question)}>重新上传并发送</Button>
              )}
              {chat.sendError.kind === 'image' && (
                <Button size="small" onClick={() => imageTrigger.current?.click()}>重新上传</Button>
              )}
              {chat.sendError.kind === 'documents' && (
                <Button size="small" onClick={() => documentTrigger.current?.click()}>重新选择资料</Button>
              )}
            </div>}
            <ChatToolbar
            documentTrigger={documentTrigger} imageTrigger={imageTrigger}
            activeId={activeId} draftScope={draft.documentScope} image={draft.image}
            busy={conversationBusy} streaming={streaming} onStreamingChange={setStreaming}
            onScopeChange={(documentScope) => {
              updateDraft({ documentScope })
              if (chat.sendError?.kind === 'documents') chat.clearError(activeId)
            }}
            onDocumentsChange={updateDocuments} onImageChange={changeImage}
          /></>}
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
        <p>确定要退出登录吗？</p>
      </Modal>
    </div>
  )
}
