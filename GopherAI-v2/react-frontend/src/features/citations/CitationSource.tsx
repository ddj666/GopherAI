import type { ReferenceChecks } from '../documents/useDocumentAvailability'
import { CitationViewer } from './CitationViewer'
import { useEffect, useRef, useState } from 'react'
import { readDocument } from '../documents/api/documents'

export interface SourceEntry {
  key: string
  ids: string[]
  fileName: string
  lineLabel?: string
  startLine?: number
  endLine?: number
  heading?: string
  excerpt?: string
  documentId?: string
  sectionId?: string
  deleted: boolean
}

interface NearbyLine {
  number: number
  text: string
  cited: boolean
}

function excerptContext(content: string, startLine: number, endLine: number): NearbyLine[] {
  const lines = content.replace(/^\uFEFF/, '').split(/\r\n|\r|\n/)
  const first = Math.max(1, startLine - 2)
  const last = Math.min(lines.length, endLine + 2)
  return lines.slice(first - 1, last).map((line, index) => {
    const number = first + index
    const text = line.length <= 1000 ? line : line.slice(0, 1000) + '…'
    return { number, text, cited: number >= startLine && number <= endLine }
  })
}

export function CitationSource({ source, id, number, returnToAnswer, checks }: {
  checks: ReferenceChecks
  source: SourceEntry
  id: string
  number: number
  returnToAnswer: () => void
}) {
  const [view, setView] = useState(false)
  const [nearby, setNearby] = useState<NearbyLine[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(false)
  const request = useRef<AbortController | null>(null)
  useEffect(() => {
    if (source.documentId) checks.ensure(source.documentId)
  }, [source.documentId, checks])
  useEffect(() => () => request.current?.abort(), [source.documentId, source.deleted])

  async function toggleNearby() {
    if (nearby) {
      setNearby(null)
      return
    }
    if (source.deleted || !source.documentId || source.startLine === undefined || source.endLine === undefined || loading) return
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    setError(false)
    try {
      const { content } = await readDocument(source.documentId, controller.signal)
      if (!controller.signal.aborted) setNearby(excerptContext(content, source.startLine, source.endLine))
    } catch {
      if (!controller.signal.aborted) {
        setError(true)
        checks.refreshDocuments()
      }
    } finally {
      if (!controller.signal.aborted) setLoading(false)
    }
  }

  const name = (
    <>
      <span className="turn-source-badge">{number}</span>
      <span className="turn-source-name">{source.fileName}</span>
      {source.lineLabel && <span className="turn-source-lines">{source.lineLabel}</span>}
    </>
  )
  const className = 'turn-source' + (source.deleted ? ' is-deleted' : '')
  if (!source.excerpt && !source.heading && !source.sectionId) {
    return <div className={className + ' is-static'}>{name}</div>
  }

  return (
    <details id={id} className={className}>
      <summary>{name}</summary>
      <div className="turn-source-body">
        {source.heading && <strong className="turn-source-heading">{source.heading}</strong>}
        {source.excerpt && <blockquote className="turn-source-excerpt"><mark>{source.excerpt}</mark></blockquote>}
        {source.deleted && <p className="turn-source-gone">文件已删除，保留当时摘录。</p>}
        {source.documentId && source.sectionId && !source.deleted && (
          <>
            <button type="button" className="turn-source-action" aria-haspopup="dialog"
              onClick={() => setView(true)}>查看原文位置</button>
            {view && <CitationViewer recheck={checks.refreshDocuments} documentId={source.documentId} sectionId={source.sectionId}
              fileName={source.fileName} excerpt={source.excerpt} close={() => setView(false)}
              returnToAnswer={returnToAnswer} />}
          </>
        )}
        {source.documentId && !source.sectionId && !source.deleted && source.startLine !== undefined && (
          <button type="button" className="turn-source-action" aria-expanded={nearby !== null}
            disabled={loading} onClick={() => void toggleNearby()}>
            {loading ? '正在读取原文…' : nearby ? '收起附近内容' : '查看附近内容'}
          </button>
        )}
        {error && !source.deleted && <p className="turn-source-gone" role="status">原文暂不可用，仍可查看当时摘录。</p>}
        {nearby && !source.deleted && (
          <pre className="turn-source-context">{nearby.map(({ number, text, cited }) => (
            <span key={number}>
              <span className="turn-source-line-number">{number} </span>
              {cited ? <mark>{text}</mark> : text}
            </span>
          ))}</pre>
        )}
        <button type="button" className="turn-source-action" onClick={returnToAnswer}>返回回答</button>
      </div>
    </details>
  )
}
