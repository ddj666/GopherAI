import './answer.css'
import { loadAnswerPart } from '../utils/loadAnswerPart'
import type { ReferenceChecks } from '../../documents/useDocumentAvailability'
import { sectionKey } from '../../citations/section'
import { lazy, Suspense, memo, useId, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import type { DocumentCitation } from '../../citations/types'
import { ChatImage } from '../../images/ChatImage'
import { CitationSource, type SourceEntry } from '../../citations/CitationSource'
import { ExecutionDetails } from './ExecutionDetails'
import { TaskPanel } from './TaskPanel'
import { RecoveryPanel } from './RecoveryPanel'
import type { RecoveryHandler } from '../utils/recovery'
import type { ChatMessage, Turn } from '../utils/chatMessages'

const MarkdownAnswer = lazy(() => loadAnswerPart(
  () => import('./MarkdownAnswer').then(m => ({ default: m.MarkdownAnswer })),
  { default: ({ text }: { text: string }) => <span style={{ whiteSpace: 'pre-wrap' }}>{text}</span> },
))

function sourceId(turnKey: string, number: number) {
  return turnKey + '-source-' + number
}

function lineLabel(citation: DocumentCitation) {
  return '第 ' + citation.startLine +
    (citation.startLine === citation.endLine ? '' : ' 至 ' + citation.endLine) + ' 行'
}

// Historical messages may contain the source name without an excerpt.
function buildSources(answer: ChatMessage | undefined, documents: ReferenceChecks): SourceEntry[] {
  if (!answer) return []
  const entries = new Map<string, SourceEntry>()
  const order: SourceEntry[] = []

  for (const citation of answer.citations ?? []) {
    const sectionId = sectionKey(citation.sectionId)
    const position = sectionId ? ['section', sectionId] : ['lines', citation.startLine, citation.endLine]
    const key = JSON.stringify([citation.documentId ?? citation.fileName, ...position, citation.excerpt])
    const merged = entries.get(key)
    if (merged) {
      if (!merged.ids.includes(citation.id)) merged.ids.push(citation.id)
      continue
    }
    const entry: SourceEntry = {
      key: 'citation:' + key,
      ids: [citation.id],
      fileName: citation.fileName,
      lineLabel: lineLabel(citation),
      heading: citation.heading,
      excerpt: citation.excerpt,
      documentId: citation.documentId, sectionId,
      startLine: citation.startLine,
      endLine: citation.endLine,
      deleted: false,
    }
    entries.set(key, entry)
    order.push(entry)
  }

  const known = new Set(order.map(({ fileName }) => fileName))
  for (const source of answer.sources ?? []) {
    if (!source || known.has(source)) continue
    known.add(source)
    order.push({
      key: 'source:' + source, ids: [], fileName: source, deleted: false,
    })
  }

  for (const entry of order) {
    entry.deleted = entry.documentId !== undefined && !!documents.deleted?.has(entry.documentId)
  }
  return order
}

interface TurnUnitProps {
  turn: Turn
  /** 本会话是否有请求在跑；正常流式时 user 消息没有 status，处理中要从这里派生。 */
  live: boolean
  busy: boolean
  documents: ReferenceChecks
  onRetry?: RecoveryHandler
  highlightedMessage?: number
}

export const TurnUnit = memo(function TurnUnit({ turn, live, busy, documents, onRetry, highlightedMessage }: TurnUnitProps) {
  const { question, answer } = turn
  const sources = buildSources(answer, documents)
  const prefix = useId()
  const article = useRef<HTMLElement>(null)
  const [fresh] = useState(() => live && answer?.pending && !question?.messageId)
  const wasPending = useRef(false)
  const hadRecovery = useRef(question?.recovered)
  useLayoutEffect(() => {
    if (wasPending.current && !answer?.pending) article.current?.setAttribute('data-settled', '')
    if (answer?.pending && !wasPending.current) {
      article.current?.removeAttribute('data-settled')
      article.current?.classList.remove('has-new-sources', 'is-recovered')
    }
    if (wasPending.current && !answer?.pending && sources.length) article.current?.classList.add('has-new-sources')
    if (!hadRecovery.current && question?.recovered) article.current?.classList.add('is-recovered')
    hadRecovery.current = question?.recovered
    wasPending.current = Boolean(answer?.pending)
  }, [answer?.pending, question?.recovered, sources.length])
  const steps = answer?.steps ?? question?.steps ?? []
  const returnMarker = useRef<HTMLButtonElement | null>(null)
  const answerBody = useRef<HTMLDivElement | null>(null)
  const sourcesById = new Map(sources.flatMap(({ ids }, index) => ids.map((id) => [id, index + 1] as const)))

  function jumpToAnswer() {
    const target = returnMarker.current?.isConnected ? returnMarker.current : answerBody.current
    target?.focus({ preventScroll: true })
    target?.scrollIntoView({ block: 'nearest' })
  }

  function renderCitation(id: string, raw: string) {
    const number = sourcesById.get(id)
    if (number === undefined || !(sources[number - 1].excerpt || sources[number - 1].heading)) return raw
    const targetId = sourceId(prefix, number)
    return (
      <button type="button" className="turn-ref turn-ref-link" aria-label={'查看参考资料 ' + number}
        aria-controls={targetId} onClick={(event) => {
          const target = document.getElementById(targetId)
          if (!(target instanceof HTMLDetailsElement) || !article.current?.contains(target)) return
          returnMarker.current = event.currentTarget
          target.open = true
          target.querySelector('summary')?.focus({ preventScroll: true })
          target.scrollIntoView({ block: 'nearest' })
        }}>[{number}]</button>
    )
  }

  const hasOrphanAnswer = !question && Boolean(answer)
  const answerLabel = hasOrphanAnswer ? '回答' : ''
  const sourceLabel = sources.length ? '参考资料' : ''

  const plan = answer?.taskPlan ?? question?.taskPlan
  const executionId = answer?.executionId ?? question?.executionId
  const terminal = answer?.status ?? question?.status
  const [visible, setVisible] = useState<{ id: string; ms: number }>()
  const hasText = !!answer?.content.trim()
  const sentAt = answer?.sentAt
  const measured = visible?.id === executionId
  const watching = useRef<string | undefined>(undefined)
  useLayoutEffect(() => {
    if (!executionId || !answer?.pending || hasText || document.hidden) return
    watching.current = executionId
    const hide = () => { if (document.hidden) watching.current = undefined }
    document.addEventListener('visibilitychange', hide)
    return () => document.removeEventListener('visibilitychange', hide)
  }, [answer?.pending, executionId, hasText])
  // A foreground frame with a non-empty answer in the viewport is a proxy,
  // not a paint timestamp. Do not time history restores or a later tab visit.
  useLayoutEffect(() => {
    if (measured || !executionId || watching.current !== executionId || sentAt == null || !hasText || document.hidden) return
    const frame = requestAnimationFrame(() => {
      const box = answerBody.current?.getBoundingClientRect()
      if (document.hidden || !box || box.bottom <= 0 || box.top >= innerHeight || !box.height) return
      setVisible({ id: executionId, ms: Math.round(performance.now() - sentAt) })
    })
    return () => cancelAnimationFrame(frame)
  }, [executionId, sentAt, hasText, measured])
  const processing = live && Boolean(answer?.pending)

  // 来源卡片逐张亮起：超过 6 张就缩小错开间隔，保证最后一张在 1000ms 内结束。
  const sourceStagger = sources.length > 1
    ? Math.min(38, Math.floor((1000 - 280) / (sources.length - 1)))
    : 38

  return (
    <article ref={article} className={fresh ? 'turn is-new' : 'turn'}>
      {question && (
        <div className="turn-question">
          <h2 className="turn-ask" data-history-message={question.id}
            data-search-highlight={highlightedMessage !== undefined && question.messageId === highlightedMessage || undefined}>{question.content}</h2>
          {question.imageId && (
            <div className="turn-image">
              <ChatImage imageId={question.imageId} imageWidth={question.imageWidth}
                imageHeight={question.imageHeight} />
            </div>
          )}
        </div>
      )}

      {!question && answer && <p className="turn-label">{answerLabel}</p>}
      <TaskPanel key={plan?.executionId ?? turn.key} plan={plan} steps={steps} live={processing} />
      <RecoveryPanel turn={turn} live={processing} busy={busy} onRetry={onRetry} />

      {answer?.content && (
        <div className="turn-body" ref={answerBody} tabIndex={-1} data-history-message={answer.id}
          data-search-highlight={highlightedMessage !== undefined && answer.messageId === highlightedMessage || undefined}>
          <Suspense fallback={<span style={{ whiteSpace: 'pre-wrap' }}>{answer.content}</span>}>
            <MarkdownAnswer pending={processing} text={answer.content} citations={answer.citations} citation={renderCitation} />
          </Suspense>
        </div>
      )}
      {sources.length > 0 && (
        <>
          <p className="turn-label">{sourceLabel}</p>
          <ul className="turn-sources">
            {sources.map((source, index) => (
              <li key={source.key}
                style={{ '--i': index, '--st': sourceStagger + 'ms' } as CSSProperties}>
                <CitationSource checks={documents} source={source} id={sourceId(prefix, index + 1)} number={index + 1} returnToAnswer={jumpToAnswer} />
              </li>
            ))}
          </ul>
        </>
      )}
      {turn.requestId && executionId && !processing && (terminal === 'completed' || terminal === 'failed' || terminal === 'stopped') &&
        <ExecutionDetails firstVisibleMs={measured ? visible?.ms : undefined} key={turn.requestId + ':' + executionId} requestId={turn.requestId} executionId={executionId} steps={steps} />}
    </article>
  )
}, (prev, next) =>
  prev.turn.key === next.turn.key &&
  prev.turn.requestId === next.turn.requestId &&
  prev.turn.question === next.turn.question &&
  prev.turn.answer === next.turn.answer &&
  prev.live === next.live && prev.busy === next.busy &&
  prev.documents === next.documents &&
  prev.onRetry === next.onRetry && prev.highlightedMessage === next.highlightedMessage)
