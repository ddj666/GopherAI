import { AppIcon } from '../../shared/ui/AppIcon'
import { Button } from 'antd'
import { lazy, Suspense, useEffect, useId, useRef, useState, type RefObject } from 'react'
import { getDocumentScope, type DocumentScope } from './api/documents'

const DocumentDialog = lazy(() => import('./DocumentDialog'))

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
  const [open, setOpen] = useState(false)
  const [savedScope, setScope] = useState<DocumentScope>(() => draftScope ?? { mode: 'all', documents: [] })
  const [known, setKnown] = useState(!sessionId)
  const initial = useRef<AbortController>(null)

  useEffect(() => {
    if (!sessionId) return
    const controller = new AbortController()
    initial.current = controller
    void getDocumentScope(sessionId, controller.signal).then(value => {
      if (!controller.signal.aborted) {
        setScope(value)
        setKnown(true)
      }
    }).catch(() => {
      // Opening the dialog retries the request.
    })
    return () => controller.abort()
  }, [sessionId])

  const scope = !sessionId && draftScope ? draftScope : savedScope
  const count = scope.documents.filter(doc => doc.available).length
  let label = known ? '全部资料' : '资料范围'
  if (scope.mode === 'selected') {
    label = sessionId ? '已选资料已删除，重新选择资料' : '请选择资料范围'
    if (count) label = '已选 ' + count + ' 份'
  }

  return (
    <div className="chat-document">
      <Button type="text" ref={trigger} title={label} aria-label={label} htmlType="button" aria-haspopup="dialog" aria-controls={titleId + '-panel'}
        onClick={() => { initial.current?.abort(); setOpen(true) }}>
        <AppIcon name="folder" /><span className="scope-label">{known && scope.mode === 'selected' && !count ? '重选资料' : label}</span><AppIcon name="down" size={14} />
      </Button>
      {open && (
        <Suspense fallback={<span role="status">正在加载资料…</span>}>
          <DocumentDialog titleId={titleId} sessionId={sessionId} scope={scope} setScope={setScope}
            onLoaded={() => setKnown(true)} onClose={() => setOpen(false)}
            onDraftScopeChange={onDraftScopeChange} onDocumentsChange={onDocumentsChange} />
        </Suspense>
      )}
    </div>
  )
}
