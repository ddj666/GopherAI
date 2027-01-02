import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { api, checkResult, type ApiResult } from '../../shared/api/client'
import { readDocument } from '../documents/api/documents'
import { uniqueOffset } from './section'

interface Section {
  sectionId: string
  position: number
  heading: string
  startLine: number
  endLine: number
  text: string
}
interface Context extends ApiResult {
  documentId: string
  targetSectionId: string
  sections: Section[]
}
interface Props {
  recheck: () => void
  documentId: string
  sectionId: string
  fileName: string
  excerpt?: string
  close: () => void
  returnToAnswer: () => void
}

function Highlight({ text, excerpt }: { text: string; excerpt?: string }) {
  const offset = uniqueOffset(text, excerpt)
  if (offset < 0 || !excerpt) return <mark>{text}</mark>
  return <>{text.slice(0, offset)}<mark>{excerpt}</mark>{text.slice(offset + excerpt.length)}</>
}

export function CitationViewer({ recheck, documentId, sectionId, fileName, excerpt, close, returnToAnswer }: Props) {
  const modal = useRef<HTMLDialogElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const title = useId()
  const [full, setFull] = useState(false)
  const [version, setVersion] = useState(0)
  const [result, setResult] = useState<Section[] | string>()
  const [error, setError] = useState(false)

  useLayoutEffect(() => {
    const dialog = modal.current!
    const opener = document.activeElement
    dialog.showModal()
    return () => {
      dialog.close()
      if (opener instanceof HTMLElement) opener.focus({ preventScroll: true })
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    const signal = controller.signal
    async function load() {
      if (full) return (await readDocument(documentId, signal)).content
      const path = '/file/documents/' + encodeURIComponent(documentId) + '/sections/' + sectionId + '/context'
      const { data } = await api.get<Context>(path, { signal })
      checkResult(data, '原文暂不可用')
      if (data.documentId !== documentId || data.targetSectionId !== sectionId ||
        !data.sections.some(s => s.sectionId === sectionId)) throw new Error('原文位置无效')
      return data.sections
    }
    void load().then(value => {
      if (!signal.aborted) setResult(value)
    }).catch(() => {
      if (!signal.aborted) {
        setError(true)
        recheck()
      }
    })
    return () => controller.abort()
  }, [documentId, sectionId, full, version, recheck])

  useLayoutEffect(() => {
    const box = content.current
    const target = box?.querySelector<HTMLElement>('[data-target]')
    if (box) box.scrollTop = target ? target.offsetTop - Math.max(16, (box.clientHeight - target.offsetHeight) / 2) : 0
  }, [result])
  function reload(next: boolean) {
    setResult(undefined)
    setError(false)
    setFull(next)
    setVersion(n => n + 1)
  }
  return createPortal(
    <dialog ref={modal} className="citation-viewer" aria-labelledby={title}
      onCancel={e => { e.preventDefault(); close() }}>
      <header><strong id={title}>{fileName}</strong>
        <button className="turn-source-action" onClick={close}>关闭</button></header>
      <div ref={content} className="citation-scroll" tabIndex={0}>
        {error ? <p role="status">原文暂不可用，仍可查看当时摘录。
          <button className="turn-source-action" onClick={() => reload(full)}>重试</button></p>
          : typeof result === 'string' ? <pre>{result}</pre>
          : result ? result.map(section => {
            const hit = section.sectionId === sectionId
            return <section key={section.sectionId} data-target={hit || undefined}>
              <small>{hit && '引用位置 · '}{section.heading} 第 {section.startLine}
                {section.endLine !== section.startLine && ' 至 ' + section.endLine} 行</small>
              <pre>{hit ? <Highlight text={section.text} excerpt={excerpt} /> : section.text}</pre>
            </section>
          }) : <p role="status">正在读取原文…</p>}
      </div>
      <footer>
        <button className="turn-source-action" onClick={() => reload(!full)}>{full ? '回到引用位置' : '查看完整资料'}</button>
        <button className="turn-source-action" onClick={() => { close(); requestAnimationFrame(returnToAnswer) }}>返回回答</button>
      </footer>
    </dialog>, document.body)
}
