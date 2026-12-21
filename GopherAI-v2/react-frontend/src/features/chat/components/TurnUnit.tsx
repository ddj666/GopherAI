import { Button } from 'antd'
import { lazy, Suspense, memo, useRef, type CSSProperties } from 'react'
import type { DocumentCitation } from '../../citations/types'
import { ChatImage } from '../../images/ChatImage'
import { CitationSource, type SourceEntry } from '../../citations/CitationSource'
import { TaskPanel } from './TaskPanel'
import { ChatProgress } from './ChatProgress'
import { recoveryFor, type RecoveryHandler } from '../utils/recovery'
import { ToolSteps } from './ToolSteps'
import type { ChatMessage, Turn } from '../utils/chatMessages'

const MarkdownAnswer = lazy(() => import('./MarkdownAnswer').then(m => ({ default: m.MarkdownAnswer })))

function sourceId(turnKey: string, number: number) {
  return turnKey + '-source-' + number
}

function lineLabel(citation: DocumentCitation) {
  return '第 ' + citation.startLine +
    (citation.startLine === citation.endLine ? '' : ' 至 ' + citation.endLine) + ' 行'
}

// Historical messages may contain the source name without an excerpt.
function buildSources(answer: ChatMessage | undefined, documents: Set<string> | null): SourceEntry[] {
  if (!answer) return []
  const entries = new Map<string, SourceEntry>()
  const order: SourceEntry[] = []

  for (const citation of answer.citations ?? []) {
    const key = [citation.documentId ?? citation.fileName, citation.startLine, citation.endLine, citation.excerpt].join('\u0000')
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
      documentId: citation.documentId,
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
    entry.deleted = documents !== null && entry.documentId !== undefined && !documents.has(entry.documentId)
  }
  return order
}

interface TurnUnitProps {
  turn: Turn
  /** 本会话是否有请求在跑；正常流式时 user 消息没有 status，处理中要从这里派生。 */
  live: boolean
  busy: boolean
  /** 这一轮是刚翻页插进来的，插入动效走 is-inserted。 */
  inserted: boolean
  documents: Set<string> | null
  onRetry?: RecoveryHandler
  highlightedMessage?: number
}

export const TurnUnit = memo(function TurnUnit({ turn, live, busy, inserted, documents, onRetry, highlightedMessage }: TurnUnitProps) {
  const { question, answer } = turn
  const sources = buildSources(answer, documents)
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
    if (number === undefined) return raw
    const targetId = sourceId(turn.key, number)
    return (
      <button type="button" className="turn-ref turn-ref-link" aria-label={'查看参考资料 ' + number}
        aria-controls={targetId} onClick={(event) => {
          const target = document.getElementById(targetId)
          if (!(target instanceof HTMLDetailsElement)) return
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

  const status = question?.status ?? answer?.status
  const failed = status === 'failed'
  const processing = status === 'processing' || (live && Boolean(answer?.pending))
  const recovery = recoveryFor(turn)
  const showStatus = Boolean(turn.requestId) && (processing || recovery)

  // 状态条擦入：状态一变就换 key 重挂载，动画重新从左擦入。
  const statusKey = showStatus
    ? [processing ? 'processing' : status, recovery?.action ?? ''].join('|')
    : ''

  // 来源卡片逐张亮起：超过 6 张就缩小错开间隔，保证最后一张在 1000ms 内结束。
  const sourceStagger = sources.length > 1
    ? Math.min(38, Math.floor((1000 - 280) / (sources.length - 1)))
    : 38

  return (
    <article className={inserted ? 'turn is-inserted' : 'turn'}>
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

      {showStatus && (
        <div key={statusKey}
          className={'turn-status' + (processing ? ' is-live' : ' is-warn') + (failed ? ' is-failed' : '')}>
          {processing ? <ChatProgress progress={answer?.progress} /> : (
            <p className="turn-status-text" role="status">
              <span className="turn-status-dot" aria-hidden="true" />
              {recovery?.text}
            </p>
          )}
          {recovery && question && onRetry && (!processing || !live) && (
            <Button htmlType="button" size="small" danger={failed} disabled={busy}
              onClick={() => onRetry(question, recovery.action, recovery.city)}>
              {recovery.label}
            </Button>
          )}
        </div>
      )}

      {!question && answer && <p className="turn-label">{answerLabel}</p>}

      <TaskPanel plan={answer?.taskPlan ?? question?.taskPlan} />
      <ToolSteps steps={steps} live={processing} />

      {answer?.content && (
        <div className="turn-body" ref={answerBody} tabIndex={-1} data-history-message={answer.id}
          data-search-highlight={highlightedMessage !== undefined && answer.messageId === highlightedMessage || undefined}>
          <Suspense fallback={<span style={{ whiteSpace: 'pre-wrap' }}>{answer.content}</span>}>
            <MarkdownAnswer text={answer.content} citation={renderCitation} />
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
                <CitationSource source={source} id={sourceId(turn.key, index + 1)} number={index + 1} returnToAnswer={jumpToAnswer} />
              </li>
            ))}
          </ul>
        </>
      )}
    </article>
  )
}, (prev, next) =>
  prev.turn.key === next.turn.key &&
  prev.turn.requestId === next.turn.requestId &&
  prev.turn.question === next.turn.question &&
  prev.turn.answer === next.turn.answer &&
  prev.live === next.live && prev.busy === next.busy &&
  prev.inserted === next.inserted && prev.documents === next.documents &&
  prev.onRetry === next.onRetry && prev.highlightedMessage === next.highlightedMessage)
