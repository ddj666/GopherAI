import { Alert, Button, Input, Modal, Select } from 'antd'
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { apiErrorMessage } from '../../shared/api/client'
import { deleteMemory, listMemories, saveMemory, type MemoryInput, type MemoryKind, type SessionMemory } from './api/memories'

const kinds: { value: MemoryKind; label: string }[] = [
  { value: 'decision', label: '决定' },
  { value: 'preference', label: '偏好' },
  { value: 'constraint', label: '约束' },
]

type Editor = MemoryInput & { id?: number }
const emptyEditor: Editor = { key: '', kind: 'decision', content: '' }

export function SessionMemories({ sessionId, onClose, onSource }: {
  sessionId: string
  onClose: () => void
  onSource: (messageId: number) => void
}) {
  const [items, setItems] = useState<SessionMemory[]>([])
  const [loading, setLoading] = useState(true)
  const [retry, setRetry] = useState(0)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [editor, setEditor] = useState<Editor>()
  const [confirming, setConfirming] = useState<number>()
  const panel = useRef<HTMLDivElement>(null)
  const mutation = useRef<AbortController | null>(null)

  // 表单或确认按钮被移除时，保留弹窗原有的键盘导航和 Escape 关闭行为。
  useLayoutEffect(() => {
    if (!loading && !saving && document.activeElement === document.body) {
      panel.current?.focus({ preventScroll: true })
    }
  }, [loading, saving, editor, confirming])

  useEffect(() => {
    const controller = new AbortController()
    listMemories(sessionId, controller.signal).then((rows) => {
      if (!controller.signal.aborted) setItems(rows)
    }).catch((failure: unknown) => {
      if (!controller.signal.aborted) setError(apiErrorMessage(failure, '无法读取会话记忆'))
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
    return () => {
      controller.abort()
      mutation.current?.abort()
    }
  }, [sessionId, retry])

  async function apply(change: (signal: AbortSignal) => Promise<void>) {
    if (mutation.current) return
    const controller = new AbortController()
    mutation.current = controller
    setSaving(true)
    setError('')
    try {
      await change(controller.signal)
    } catch (failure) {
      if (!controller.signal.aborted) setError(apiErrorMessage(failure, '无法更新会话记忆'))
    } finally {
      if (!controller.signal.aborted) {
        mutation.current = null
        setSaving(false)
      }
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!editor || !editor.key.trim() || !editor.content.trim()) return
    const { id, ...input } = editor
    void apply(async (signal) => {
      const saved = await saveMemory(sessionId, input, signal, id)
      if (signal.aborted) return
      setItems((current) => id === undefined
        ? [saved, ...current]
        : current.map((item) => item.id === id ? saved : item))
      setEditor(undefined)
    })
  }

  function remove(id: number) {
    void apply(async (signal) => {
      await deleteMemory(sessionId, id, signal)
      if (signal.aborted) return
      setItems((current) => current.filter((item) => item.id !== id))
      setConfirming(undefined)
    })
  }

  return (
    <Modal open title="会话记忆" footer={null} onCancel={onClose} closable={!saving} keyboard={!saving}
      maskClosable={!saving} transitionName="" maskTransitionName="">
      <div className="chat-memory-panel" ref={panel} tabIndex={-1} role="group" aria-label="记忆事项">
        {loading && <p role="status">正在读取会话记忆…</p>}
        {error && <Alert type="error" title={error} />}
        {error && !editor && confirming === undefined && !loading && (
          <Button onClick={() => { setError(''); setLoading(true); setRetry((count) => count + 1) }}>重新读取</Button>
        )}
        {!loading && !error && items.length === 0 && <p>此会话还没有保存事项。</p>}
        <ul className="chat-memory-list">
          {items.map((item) => (
            <li key={item.id}>
              <strong>{item.key}</strong>
              <span>{kinds.find(({ value }) => value === item.kind)?.label}</span>
              <p>{item.content}</p>
              <div className="chat-memory-actions">
                {confirming === item.id ? (
                  <>
                    <span>删除这条事项？</span>
                    <Button size="small" danger disabled={saving} onClick={() => remove(item.id)}>确认删除</Button>
                    <Button size="small" disabled={saving} onClick={() => setConfirming(undefined)}>取消</Button>
                  </>
                ) : (
                  <>
                    {item.sourceMessageId !== undefined && (
                      <Button size="small" disabled={saving} onClick={() => { if (item.sourceMessageId !== undefined) onSource(item.sourceMessageId) }}>查看来源</Button>
                    )}
                    <Button size="small" disabled={saving} onClick={() => { setError(''); setEditor({ id: item.id, key: item.key, kind: item.kind, content: item.content }); setConfirming(undefined) }}>修改</Button>
                    <Button size="small" disabled={saving} onClick={() => { setError(''); setEditor(undefined); setConfirming(item.id) }}>删除</Button>
                  </>
                )}
              </div>
            </li>
          ))}
        </ul>
        {editor ? (
          <form className="chat-memory-form" onSubmit={submit}>
            <label>事项名称
              <Input value={editor.key} disabled={saving || editor.id !== undefined} maxLength={64}
                onChange={(event) => setEditor({ ...editor, key: event.target.value })} />
            </label>
            <label>类别
              <Select value={editor.kind} options={kinds} disabled={saving}
                onChange={(kind) => setEditor({ ...editor, kind })} aria-label="事项类别" />
            </label>
            <label>内容
              <Input.TextArea value={editor.content} disabled={saving} maxLength={320} autoSize
                onChange={(event) => setEditor({ ...editor, content: event.target.value })} />
            </label>
            <div className="chat-memory-actions">
              <Button type="primary" htmlType="submit" loading={saving}
                disabled={!editor.key.trim() || !editor.content.trim()}>保存</Button>
              <Button disabled={saving} onClick={() => { setEditor(undefined); setError('') }}>取消</Button>
            </div>
          </form>
        ) : (
          <Button disabled={loading || saving || items.length >= 20}
            onClick={() => { setError(''); setConfirming(undefined); setEditor(emptyEditor) }}>添加事项</Button>
        )}
      </div>
    </Modal>
  )
}
