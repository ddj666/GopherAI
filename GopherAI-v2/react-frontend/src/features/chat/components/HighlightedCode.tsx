import hljs from 'highlight.js/lib/common'
import 'highlight.js/styles/github-dark.css'

export default function HighlightedCode({ text, language }: { text: string; language: string }) {
  if (!hljs.getLanguage(language)) return text
  // 仅渲染高亮器转义后的代码，原始 Markdown 不作为 HTML 注入。
  const result = hljs.highlight(text, { language, ignoreIllegals: true })
  return <span dangerouslySetInnerHTML={{ __html: result.value }} />
}
