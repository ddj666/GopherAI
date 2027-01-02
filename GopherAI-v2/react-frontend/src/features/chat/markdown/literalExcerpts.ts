export type AnswerPart = { literal: boolean; text: string }

// Match the server's whole-line, whole-excerpt contract before Markdown
// decodes entities, strips HTML or interprets emphasis. Never stringify JSON.
export function answerParts(text: string, excerpts: readonly string[]): AnswerPart[] {
  const raw = [...new Set(excerpts.map(s => s.trim()))].filter(s => {
    if (!/^[{[]/.test(s) || s.length > 65536 || new TextEncoder().encode(s).length > 65536) return false
    try { JSON.parse(s); return true } catch { return false }
  })
  if (!raw.length) return [{ literal: false, text }]
  const parts: AnswerPart[] = []
  let fence = ''
  let cursor = 0
  for (let i = 0; i < text.length;) {
    const newline = text.indexOf('\n', i)
    const end = newline < 0 ? text.length : newline
    const line = text.slice(i, end)
    const marker = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line)
    if (marker) {
      if (!fence && !(marker[1][0] === '`' && marker[2].includes('`'))) fence = marker[1]
      else if (fence && marker[1].startsWith(fence) && !marker[2].trim()) fence = ''
    } else if (!fence && /^[ \t]*[{[]/.test(line)) {
      const at = i + line.search(/[{[]/)
      const value = raw.find(s => text.startsWith(s, at) && /^[ \t\r]*(?:\n|$)/.test(text.slice(at + s.length)))
      if (value) {
        if (cursor < i) parts.push({ literal: false, text: text.slice(cursor, i) })
        const next = text.indexOf('\n', at + value.length)
        cursor = next < 0 ? text.length : next
        parts.push({ literal: true, text: text.slice(i, cursor) })
        i = cursor + 1
        continue
      }
    }
    i = end + 1
  }
  if (cursor < text.length) parts.push({ literal: false, text: text.slice(cursor) })
  return parts
}
