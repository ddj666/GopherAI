import type { Element, ElementContent, Root, Text } from 'hast'
import { decodeString } from 'micromark-util-decode-string'

// A soft break can span block quote prefixes or list indentation. Only
// discard a structural prefix if the remaining decoded line matches exactly.
function splitLine(raw: string, value: string, offset: number, literal: (at: number) => boolean): ElementContent[] {
  const decoded = decodeString(raw)
  const extra = decoded.length - value.length
  if (extra < 0 || !/^[> \t]*$/.test(raw.slice(0, extra)) || decoded.slice(extra) !== value) {
    return [{ type: 'text', value }]
  }
  const parts: ElementContent[] = []
  let cursor = extra
  for (const match of raw.matchAll(/\[D\d+\]|【D\d+】/g)) {
    if (literal(offset + match.index)) continue
    let left = match.index
    while (left > cursor && raw[left - 1] === '\\') left--
    if ((match.index - left) % 2) continue
    const before = decodeString(raw.slice(cursor, match.index))
    if (before) parts.push({ type: 'text', value: before })
    const marker = match[0]
    parts.push({ type: 'element', tagName: 'span', properties: { marker }, children: [{ type: 'text', value: marker }] })
    cursor = match.index + marker.length
  }
  if (cursor < raw.length) parts.push({ type: 'text', value: decodeString(raw.slice(cursor)) })
  return parts
}

function splitText(node: Text, source: string, literal: (at: number) => boolean): ElementContent[] {
  const start = node.position?.start.offset
  const end = node.position?.end.offset
  if (start === undefined || end === undefined || !node.value.includes('D')) return [node]
  const raw = source.slice(start, end).split(/\r\n?|\n/)
  const lines = node.value.split(/(\r\n?|\n)/)
  // Decoded character references may contain newlines themselves.
  if (lines.length !== raw.length * 2 - 1) return splitLine(source.slice(start, end), node.value, start, literal)
  const parts: ElementContent[] = []
  let offset = start
  raw.forEach((line, i) => {
    if (i) parts.push({ type: 'text', value: lines[2 * i - 1] })
    parts.push(...splitLine(line, lines[2 * i], offset, literal))
    offset += line.length + (source.startsWith('\r\n', offset + line.length) ? 2 : 1)
  })
  return parts
}

// HAST offsets refer to the original Markdown, before decoding entities.
// Only verbatim JSON from the current answer's sources protects literal IDs.
function literalMarkers(source: string, excerpts: readonly string[]) {
  const spans: [number, number][] = []
  for (const excerpt of new Set(excerpts)) {
    const raw = excerpt.trim()
    if (!(raw.startsWith('{') || raw.startsWith('[')) || !raw.includes('D')) continue
    try { JSON.parse(raw) } catch { continue }
    for (let at = source.indexOf(raw); at >= 0; at = source.indexOf(raw, at + raw.length)) {
      const end = at + raw.length
      const newline = source.indexOf('\n', end)
      if (!source.slice(source.lastIndexOf('\n', at) + 1, at).trim()
          && !source.slice(end, newline < 0 ? source.length : newline).trim()) spans.push([at, end])
    }
  }
  spans.sort((a, b) => a[0] - b[0])
  let i = 0
  return (at: number) => {
    while (i < spans.length && spans[i][1] <= at) i++
    return i < spans.length && spans[i][0] <= at
  }
}

export function citationMarkers(options?: { excerpts: readonly string[] }) {
  return (root: Root, file: { toString(): string }) => {
    const source = file.toString()
    const literal = literalMarkers(source, options?.excerpts ?? [])
    function walk(parent: Root | Element) {
      const children: ElementContent[] = []
      for (const child of parent.children) {
        if (child.type === 'text') {
          for (const piece of splitText(child, source, literal)) children.push(piece)
        } else if (child.type === 'element') {
          if (!['code', 'pre', 'a'].includes(child.tagName)) walk(child)
          children.push(child)
        } else if (child.type === 'comment') children.push(child)
      }
      parent.children = children
    }
    walk(root)
  }
}
