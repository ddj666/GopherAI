import { AppIcon } from '../../../shared/ui/AppIcon'
import { createContext, lazy, memo, Suspense, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import Markdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { answerParts } from '../markdown/literalExcerpts'
import { citationMarkers } from '../markdown/citationMarkers'
import { loadAnswerPart } from '../utils/loadAnswerPart'

const Highlight = lazy(() => loadAnswerPart(
  () => import('./HighlightedCode'),
  { default: ({ text }: { text: string }) => text },
))
const Citation = createContext<(id: string, raw: string) => ReactNode>((_, raw) => raw)

function Copy({ text, label }: { text: string; label: string }) {
  const [feedback, setFeedback] = useState('')
  const timer = useRef<number>(undefined)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setFeedback('已复制')
    } catch {
      setFeedback('复制失败，请手动复制')
    }
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setFeedback(''), 2400)
  }
  return <span className="answer-copy"><span role="status">{feedback}</span>
    <button type="button" className={feedback === '已复制' ? 'is-done' : ''} onClick={copy}>
      <AppIcon name={feedback === '已复制' ? 'check' : 'copy'} size={16} />{label}
    </button></span>
}

const CodeBlock = memo(function CodeBlock({ text, language }: { text: string; language: string }) {
  return <div className="answer-code">
    <div className="answer-code-bar"><span>{language || '纯文本'}</span><Copy text={text} label="复制代码" /></div>
    <pre tabIndex={0}><code>{language
      ? <Suspense fallback={text}><Highlight text={text} language={language} /></Suspense>
      : text}</code></pre>
  </div>
})

const components: Components = {
  span: function Marker({ node, children }) {
    const render = useContext(Citation)
    const marker = node?.properties.marker
    return typeof marker === 'string' ? render(marker.slice(1, -1), marker) : <span>{children}</span>
  },
  pre({ node, children }) {
    const code = node?.children[0]
    if (code?.type !== 'element' || code.children[0]?.type !== 'text') return <pre>{children}</pre>
    const language = /language-(\S+)/.exec(String(code.properties.className))?.[1] ?? ''
    return <CodeBlock language={language} text={code.children[0].value.replace(/\n$/, '')} />
  },
  table: ({ children }) => <div className="answer-table" role="region" aria-label="回答表格" tabIndex={0}>
    <table>{children}</table>
  </div>,
  th: ({ children, style }) => <th scope="col" style={style}>{children}</th>,
  img: ({ alt }) => <span>{alt}</span>,
}

type SourceProps = { pending?: boolean; text: string; citations?: readonly { excerpt: string }[] }

const Body = memo(function Body({ text, citations, pending }: SourceProps) {
  const excerpts = citations?.map(c => c.excerpt) ?? []
  // During SSE the citation snapshot may not have arrived yet.
  if (pending && /(?:^|\n)[ \t]*(?:\{|\[(?!D\d))/.test(text)) {
    return <span style={{ whiteSpace: 'pre-wrap' }}>{text}</span>
  }
  return answerParts(text, excerpts).map((part, index) => part.literal
    ? <CodeBlock key={index} language="" text={part.text} />
    : <Markdown key={index} remarkPlugins={[remarkGfm]} rehypePlugins={[citationMarkers]} components={components} skipHtml>{part.text}</Markdown>)

})

export function MarkdownAnswer({ text, citation, citations, pending }: SourceProps & { citation: (id: string, raw: string) => ReactNode }) {
  return <Citation.Provider value={citation}>
    <div className="answer-markdown"><Body text={text} pending={pending} citations={citations} /></div>
    <Copy text={text} label="复制回答" />
  </Citation.Provider>
}
