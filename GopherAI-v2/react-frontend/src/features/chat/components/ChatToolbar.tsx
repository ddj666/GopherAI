import type { DraftScopeSnapshot } from '../../documents/scopeSnapshot'
import type { RefObject } from 'react'
import { Switch } from 'antd'
import type { DocumentScope } from '../../documents/api/documents'
import { ChatImagePicker } from '../../images/ChatImage'
import { DocumentLibrary } from '../../documents/DocumentLibrary'
import { isDraft } from '../../sessions/useChatSessions'

interface Props {
  editingScope?: DraftScopeSnapshot
  documentTrigger: RefObject<HTMLButtonElement | null>
  imageTrigger: RefObject<HTMLInputElement | null>
  activeId: string
  sessionScope?: DocumentScope
  onSaved: (scope: DocumentScope) => void
  draftScope?: DocumentScope
  image?: File
  busy: boolean
  streaming: boolean
  onScopeChange: (scope: DocumentScope) => void
  onDocumentsChange: (observed?: ReadonlySet<string>) => void
  onImageChange: (image?: File) => void
  onStreamingChange: (enabled: boolean) => void
}

export function ChatToolbar({
  documentTrigger, imageTrigger, activeId, sessionScope, editingScope, onSaved, draftScope, image, busy, streaming, onScopeChange, onDocumentsChange, onImageChange, onStreamingChange,
}: Props) {
  return (
    <div className="chat-tools">
      <DocumentLibrary trigger={documentTrigger} key={'documents:' + activeId} sessionId={isDraft(activeId) ? undefined : activeId}
        sessionScope={sessionScope} editingScope={editingScope} onSaved={onSaved} draftScope={draftScope}
        onDraftScopeChange={onScopeChange}
        onDocumentsChange={onDocumentsChange} />
      <ChatImagePicker trigger={imageTrigger} key={'image:' + activeId} file={image} disabled={busy}
        onChange={onImageChange} />
      <label className="chat-streaming" htmlFor="chat-streaming">
        <Switch id="chat-streaming" aria-label="流式输出" checked={streaming} onChange={onStreamingChange} />
        <span>流式输出</span>
      </label>
    </div>
  )
}
