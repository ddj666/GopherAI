import { Button } from 'antd'
import { useEffect, useId, useRef, useState, type RefObject, type ChangeEvent, type FormEvent } from 'react'
import { apiErrorMessage } from '../../shared/api/client'
import {
  deleteDocument, getDocumentScope, listDocuments, readDocument, reindexDocument, saveDocumentScope, uploadDocument,
  type DocumentScope, type DocumentScopeRequest, type LibraryDocument, type DocumentIndex,
} from './api/documents'

const maxBytes = 1024 * 1024
const dateFormatter = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  second: '2-digit', fractionalSecondDigits: 3, hourCycle: 'h23',
})

const allScope: DocumentScope = { mode: 'all', documents: [] }

const labels = {
  pending: '等待处理', processing: '正在建立索引', ready: '已就绪',
  failed: '索引失败', lexical: '仅关键词检索', paused: '索引已暂停',
}

function IndexProgress({ index }: { index?: DocumentIndex }) {
  const state = index?.status ?? 'lexical'
  const total = index?.totalSections ?? 0
  const done = index?.indexedSections ?? 0
  return (
    <span className="document-index" data-state={state}>
      <span>{labels[state]}</span>
      {state === 'processing' && total > 0 && <>
        <progress aria-label="已索引段落" value={done} max={total} />
        <span>{done}/{total} 段</span>
      </>}
    </span>
  )
}

interface Props {
  trigger: RefObject<HTMLButtonElement | null>
  sessionId?: string
  draftScope?: DocumentScope
  onDraftScopeChange: (scope: DocumentScope) => void
  /** 资料列表变化时把最新的 documentId 交给聊天页，用来判断引用是否已删除。 */
  onDocumentsChange?: (documentIds: string[]) => void
}

export function DocumentLibrary({ trigger, sessionId, draftScope, onDraftScopeChange, onDocumentsChange }: Props) {
  const titleId = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const lifetime = useRef<AbortController>(null)
  const initialScope = useRef<AbortController>(null)
  const activeOperation = useRef(false)
  const [scope, setScope] = useState<DocumentScope>(draftScope ?? allScope)
  const [scopeKnown, setScopeKnown] = useState(!sessionId)
  const [documents, setDocuments] = useState<LibraryDocument[]>([])
  const [selection, setSelection] = useState<string[]>([])
  const [mode, setMode] = useState<DocumentScope['mode']>('all')
  const [preview, setPreview] = useState<{ document: LibraryDocument; content: string }>()
  const [deleting, setDeleting] = useState<LibraryDocument>()
  const [busy, setBusy] = useState(false)
  const [ready, setReady] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  // 关闭时先播推回动画，播完再真正关掉；减少动效时立即关。
  const [closing, setClosing] = useState(false)
  const [open, setOpen] = useState(false)
  const [pollError, setPollError] = useState(false)
  const waiting = documents.some(({ index }) => index?.status === 'pending' || index?.status === 'processing')
  useEffect(() => {
    if (!open || !ready || busy || !waiting) return
    const controller = new AbortController()
    const { signal } = controller
    let timer: number
    async function refresh() {
      try {
        const files = await listDocuments(signal)
        if (signal.aborted || activeOperation.current) return
        // Keep unsaved choices, but never select a file removed in another window.
        const active = new Set(files.map(file => file.id))
        setDocuments(files)
        setSelection(ids => ids.filter(id => active.has(id)))
        setScope(saved => ({ ...saved, documents: saved.documents.map(doc => ({ ...doc, available: active.has(doc.id) })) }))
        setPreview(current => current && active.has(current.document.id) ? current : undefined)
        setDeleting(current => current && active.has(current.id) ? current : undefined)
        setPollError(false)
      } catch {
        if (!signal.aborted) setPollError(true)
      } finally {
        if (!signal.aborted) timer = window.setTimeout(refresh, 3000)
      }
    }
    timer = window.setTimeout(refresh, 3000)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [open, ready, busy, waiting, sessionId])

  const closeTimer = useRef<number | undefined>(undefined)

  useEffect(() => () => window.clearTimeout(closeTimer.current), [])

  useEffect(() => {
    const controller = new AbortController()
    lifetime.current = controller
    const scopeRequest = new AbortController()
    initialScope.current = scopeRequest
    if (sessionId) {
      void getDocumentScope(sessionId, scopeRequest.signal).then((value) => {
        if (!scopeRequest.signal.aborted) {
          setScope(value)
          setScopeKnown(true)
        }
      }).catch(() => {
        // Opening the panel retries loading the saved scope.
      })
    }
    return () => {
      controller.abort()
      scopeRequest.abort()
    }
  }, [sessionId])

  async function run(action: (signal: AbortSignal) => Promise<void>, fallback: string) {
    const signal = lifetime.current?.signal
    if (!signal || signal.aborted || activeOperation.current) return
    activeOperation.current = true
    setBusy(true)
    setError('')
    setNotice('')
    try {
      await action(signal)
    } catch (failure) {
      if (!signal.aborted) setError(apiErrorMessage(failure, fallback))
    } finally {
      activeOperation.current = false
      if (!signal.aborted) setBusy(false)
    }
  }

  function loadPanel() {
    initialScope.current?.abort()
    setPollError(false)
    setReady(false)
    setPreview(undefined)
    void run(async (signal) => {
      const [files, saved] = await Promise.all([
        listDocuments(signal), sessionId ? getDocumentScope(sessionId, signal) : scope,
      ])
      if (signal.aborted) return
      const active = new Set(files.map(({ id }) => id))
      const updated = { ...saved, documents: saved.documents.map((doc) => ({ ...doc, available: active.has(doc.id) })) }
      setScope(updated)
      setScopeKnown(true)
      setDocuments(files)
      setSelection(updated.documents.filter(({ available }) => available).map(({ id }) => id))
      setMode(updated.mode)
      setReady(true)
      onDocumentsChange?.(files.map(({ id }) => id))
    }, '无法读取资料，请重试')
  }

  function openPanel() {
    window.clearTimeout(closeTimer.current)
    setClosing(false)
    setOpen(true)
    dialog.current?.showModal()
    loadPanel()
  }

  /** 播完推回动画再关；减少动效时立即关。 */
  function closeWithAnimation() {
    const element = dialog.current
    if (!element) return
    setOpen(false)
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    if (reduced) {
      element.close()
      return
    }
    setClosing(true)
    window.clearTimeout(closeTimer.current)
    closeTimer.current = window.setTimeout(() => {
      closeTimer.current = undefined
      setClosing(false)
      element.close()
    }, 240)
  }

  /** 用户主动关闭：正在处理资料时不让关。 */
  function closePanel() {
    if (activeOperation.current) return
    closeWithAnimation()
  }

  function selectFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (!file) return
    if (!/\.(md|txt)$/i.test(file.name) || !file.size) {
      setError('请选择非空的 .md 或 .txt 文件')
      return
    }
    if (file.size > maxBytes) {
      setError('文档不能超过 1 MiB')
      return
    }
    void run(async (signal) => {
      const document = await uploadDocument(file, signal)
      if (signal.aborted) return
      setDocuments((items) => [document, ...items])
      setNotice('已上传 ' + document.fileName)
      onDocumentsChange?.([document.id, ...documents.map(({ id }) => id)])
    }, '文件上传失败')
  }

  function retryIndex(item: LibraryDocument) {
    void run(async (signal) => {
      await reindexDocument(item.id, signal)
      if (signal.aborted) return
      setDocuments(items => items.map(file => file.id === item.id && file.index
        ? { ...file, index: { ...file.index, status: 'pending', canRetry: false } }
        : file))
      setNotice('已提交重建，仍可使用关键词检索')
    }, '无法重新建立索引，请重新打开资料范围')
  }

  function openDocument(id: string) {
    void run(async (signal) => {
      const document = await readDocument(id, signal)
      if (!signal.aborted) setPreview(document)
    }, '无法读取原文')
  }

  function removeDocument() {
    if (!deleting) return
    const item = deleting
    void run(async (signal) => {
      await deleteDocument(item.id, signal)
      if (signal.aborted) return
      setDocuments((items) => items.filter(({ id }) => id !== item.id))
      setSelection((ids) => ids.filter((id) => id !== item.id))
      const updated = {
        ...scope,
        documents: scope.documents.map((doc) => doc.id === item.id ? { ...doc, available: false } : doc),
      }
      setScope(updated)
      if (!sessionId) onDraftScopeChange(updated)
      if (preview?.document.id === item.id) setPreview(undefined)
      setNotice('已删除 ' + item.fileName)
      onDocumentsChange?.(documents.filter(({ id }) => id !== item.id).map(({ id }) => id))
      setDeleting(undefined)
    }, '文件删除失败')
  }

  function toggleDocument(id: string, checked: boolean) {
    const next = checked ? [...selection, id] : selection.filter((value) => value !== id)
    setSelection(next)
    setMode(next.length > 0 ? 'selected' : 'all')
  }

  function saveSelection(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!ready) return
    if (mode === 'selected' && selection.length === 0) {
      setError('请勾选要使用的文件，或选择全部资料')
      return
    }
    const request: DocumentScopeRequest = mode === 'all' ? { mode } : { mode, documentIds: selection }
    void run(async (signal) => {
      const updated = sessionId ? await saveDocumentScope(sessionId, request, signal) : {
        mode: request.mode,
        documents: request.mode === 'all' ? [] : documents.filter(({ id }) => selection.includes(id))
          .map(({ id, fileName }) => ({ id, fileName, available: true })),
      }
      if (signal.aborted) return
      setScope(updated)
      if (!sessionId) onDraftScopeChange(updated)
      // 保存时正在 run() 里，activeOperation 还是 true，所以走不拦 busy 的那条。
      closeWithAnimation()
    }, '无法保存资料范围')
  }

  const available = scope.documents.filter(({ available }) => available).length
  const deletedSelection = scope.mode === 'selected' && available === 0
  let scopeLabel = '全部资料'
  if (!scopeKnown) scopeLabel = '资料范围'
  if (scope.mode === 'selected') scopeLabel = deletedSelection ? '已选资料已删除，重新选择资料' : '已选 ' + available + ' 份'

  return (
    <div className="chat-document">
      <Button ref={trigger} htmlType="button" onClick={openPanel} aria-haspopup="dialog" aria-controls={titleId + '-panel'}>
        {scopeLabel}
      </Button>
      <dialog
        id={titleId + '-panel'} ref={dialog} aria-labelledby={titleId}
        className={closing ? 'document-library-dialog is-closing' : 'document-library-dialog'}
        onCancel={(event) => {
          // 走推回动画再关；忙碌时直接不关。
          event.preventDefault()
          closePanel()
        }}
        onClose={() => { setOpen(false); setDeleting(undefined); setClosing(false) }}
      >
        <div className="document-library-heading">
          <h2 id={titleId}>资料范围</h2>
          <button type="button" className="document-library-close" aria-label="关闭资料范围" autoFocus
            disabled={busy} onClick={closePanel}>×</button>
        </div>

        <div className="document-library-upload">
          <Button htmlType="button" disabled={!ready || busy} onClick={() => input.current?.click()}>
            上传文件
          </Button>
          <input ref={input} type="file" name="file" accept=".md,.txt" aria-label="选择要上传的资料"
            hidden onChange={selectFile} />
          <span>.md 或 .txt，单份最多 1 MiB</span>
        </div>

        <p role="status" className="document-library-status">{notice || (busy ? '正在处理资料…' : '')}</p>
        {pollError && waiting && <p role="status">索引进度更新失败，稍后自动重试。</p>}
        {error && !deleting && <p role="alert" className="document-library-error">{error}</p>}
        {!ready && !busy && <Button htmlType="button" onClick={loadPanel}>重新加载</Button>}

        {ready && (
          <form onSubmit={saveSelection}>
            <fieldset disabled={busy}>
              <legend>本会话使用</legend>
              <label>
                <input type="radio" name="document-mode" value="all" checked={mode === 'all'}
                  onChange={() => { setMode('all'); setSelection([]) }} />
                全部资料
              </label>
              <label>
                <input type="radio" name="document-mode" value="selected" checked={mode === 'selected'}
                  onChange={() => setMode('selected')} />
                指定资料
              </label>
            </fieldset>
            {deletedSelection && <p role="status">当前资料已不可用，请重新选择资料或使用全部资料。</p>}
            {documents.length === 0 && <p className="chat-empty">暂无资料，上传后可在其他会话使用。</p>}
            {waiting && <p className="document-index-note">建立索引期间仍可使用关键词提问。</p>}
            {documents.length > 0 && (
              <ul className="document-library-list">
                {documents.map((item) => (
                  <li key={item.id}>
                    {mode === 'selected' && (
                      <input type="checkbox" name="documents" value={item.id}
                        checked={selection.includes(item.id)} disabled={busy}
                        aria-label={'选择 ' + item.fileName + '，' + dateFormatter.format(new Date(item.uploadedAt))}
                        onChange={(event) => toggleDocument(item.id, event.currentTarget.checked)} />
                    )}
                    <div className="document-library-item">
                      <button type="button" className="document-library-link" disabled={busy}
                        onClick={() => openDocument(item.id)}>
                        <span>{item.fileName}</span>
                        <small>{dateFormatter.format(new Date(item.uploadedAt))} · {Math.max(1, Math.ceil(item.sizeBytes / 1024))} KiB</small>
                      </button>
                      <IndexProgress index={item.index} />
                      {item.index?.status === 'failed' && (
                        <div className="document-index-failure">
                          <span>语义索引建立失败，仍可使用关键词检索。</span>
                          {item.index.canRetry && <Button htmlType="button" size="small" disabled={busy || Boolean(deleting)}
                            aria-label={'重新建立索引 ' + item.fileName} onClick={() => retryIndex(item)}>重新建立</Button>}
                        </div>
                      )}
                    </div>
                    <Button htmlType="button" size="small" disabled={busy} aria-label={'删除 ' + item.fileName}
                      onClick={() => {
                        setError('')
                        setDeleting(item)
                      }}>
                      删除
                    </Button>
                  </li>
                ))}
              </ul>
            )}
            {preview && (
              <section className="document-library-preview" aria-label="资料原文">
                <div>
                  <strong>{preview.document.fileName}</strong>
                  <Button htmlType="button" size="small" onClick={() => setPreview(undefined)}>关闭原文</Button>
                </div>
                <IndexProgress index={documents.find(item => item.id === preview.document.id)?.index} />
                <pre tabIndex={0}>{preview.content}</pre>
              </section>
            )}
            {deleting && (
              <section className="document-library-delete" aria-labelledby={titleId + '-delete'}>
                <h3 id={titleId + '-delete'}>删除资料</h3>
                <p>删除「{deleting.fileName}」后，后续对话将无法搜索该文件。历史引用仍可查看。</p>
                {error && <p role="alert" className="document-library-error">{error}</p>}
                <div className="document-library-actions">
                  <Button htmlType="button" autoFocus disabled={busy}
                    onClick={() => { setDeleting(undefined); setError('') }}>取消</Button>
                  <Button htmlType="button" danger disabled={busy} aria-busy={busy}
                    onClick={removeDocument}>{busy ? '删除中…' : '确认删除'}</Button>
                </div>
              </section>
            )}
            <div className="document-library-actions">
              <Button htmlType="submit" type="primary" disabled={busy || Boolean(deleting)} aria-busy={busy}>
                {busy ? '保存中…' : '保存范围'}
              </Button>
            </div>
          </form>
        )}
      </dialog>
    </div>
  )
}
