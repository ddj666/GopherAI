import type { DraftScopeSnapshot } from './scopeSnapshot'
import { AppIcon } from '../../shared/ui/AppIcon'
import { Button } from 'antd'
import { lazy, Suspense, useId, useState, type RefObject } from 'react'
import { type DocumentScope } from './api/documents'

const DocumentDialog = lazy(() => import('./DocumentDialog'))

interface Props {
  editingScope?: DraftScopeSnapshot
  trigger: RefObject<HTMLButtonElement | null>
  sessionId?: string
  sessionScope?: DocumentScope
  onSaved: (scope: DocumentScope) => void
  draftScope?: DocumentScope
  onDraftScopeChange: (scope: DocumentScope) => void
  /** 打开面板只报告观察到的编号，上传或删除成功后不带参数通知。 */
  onDocumentsChange?: (observed?: ReadonlySet<string>) => void
}

export function DocumentLibrary({ trigger, sessionId, sessionScope, editingScope, onSaved, draftScope, onDraftScopeChange, onDocumentsChange }: Props) {
  const titleId = useId()
  const [open, setOpen] = useState(false)
  const [savedScope, setScope] = useState<DocumentScope>(() => draftScope ?? { mode: 'all', documents: [] })
  const known = !sessionId || !!sessionScope
  const scope = sessionId ? sessionScope ?? savedScope : draftScope ?? savedScope
  const count = scope.documents.filter(doc => doc.available).length
  let label = known ? '全部资料' : '资料范围'
  if (scope.mode === 'selected') {
    label = sessionId ? '已选资料已删除，重新选择资料' : '请选择资料范围'
    if (count) label = '已选 ' + count + ' 份'
  }

  return (
    <div className="chat-document">
      <Button type="text" ref={trigger} title={label} aria-label={label} htmlType="button" aria-haspopup="dialog" aria-controls={titleId + '-panel'}
        onClick={() => { setScope(scope); setOpen(true) }}>
        <AppIcon name="folder" /><span className="scope-label">{known && scope.mode === 'selected' && !count ? '重选资料' : label}</span><AppIcon name="down" size={14} />
      </Button>
      {open && (
        <Suspense fallback={<span role="status">正在加载资料…</span>}>
          <DocumentDialog titleId={titleId} sessionId={sessionId} scope={savedScope} setScope={setScope}
            editingScope={editingScope} onSaved={onSaved} onClose={() => setOpen(false)}
            onDraftScopeChange={onDraftScopeChange} onDocumentsChange={onDocumentsChange} />
        </Suspense>
      )}
    </div>
  )
}
