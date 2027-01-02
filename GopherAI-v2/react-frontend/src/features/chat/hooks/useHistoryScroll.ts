import { useLayoutEffect, useRef, useState } from 'react'
import type { ChatMessage } from '../utils/chatMessages'

interface Position {
  top: number
  followsLatest: boolean
  anchor?: ReadingAnchor
}

export interface ReadingPoint {
  messageId: number
  turnId?: number
  role?: ChatMessage['role']
  offset: number
}

interface ReadingAnchor {
  messageId?: number
  turnId?: number
  role?: ChatMessage['role']
  id?: string
  offset?: number
  height: number
  top: number
  compensateHeight: boolean
}

type RestoredAnchor = ReadingAnchor & { adjustedTop: number }

const messageSelector = '[data-history-message]'
const bottomThreshold = 24

function scrollPosition(viewport: HTMLElement): Position {
  return {
    top: viewport.scrollTop,
    followsLatest: viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop <= bottomThreshold,
  }
}

function alignAnchor(element: HTMLElement, anchor: ReadingAnchor) {
  const item = [...element.querySelectorAll<HTMLElement>(messageSelector)]
    .find((message) => message.dataset.historyMessage === anchor.id)
  if (item && anchor.offset !== undefined) {
    element.scrollTop += item.getBoundingClientRect().top - element.getBoundingClientRect().top - anchor.offset
  } else {
    element.scrollTop = anchor.top + (anchor.compensateHeight ? element.scrollHeight - anchor.height : 0)
  }
}

function captureAnchor(element: HTMLElement, compensateHeight: boolean): ReadingAnchor {
  const bounds = element.getBoundingClientRect()
  const first = [...element.querySelectorAll<HTMLElement>(messageSelector)].find((message) => {
    const rect = message.getBoundingClientRect()
    return rect.bottom > bounds.top && rect.top < bounds.bottom
  })
  return {
    id: first?.dataset.historyMessage,
    offset: first ? first.getBoundingClientRect().top - bounds.top : undefined,
    height: element.scrollHeight,
    top: element.scrollTop,
    compensateHeight,
  }
}

export function useHistoryScroll(
  sessionId: string, messages: ChatMessage[], syncVersion?: number, prependVersion?: number,
  cachedMessages?: Record<string, ChatMessage[]>,
) {
  const viewport = useRef<HTMLElement>(null)
  const tail = useRef<HTMLDivElement>(null)
  const [awayFromBottom, setAwayFromBottom] = useState(false)
  useLayoutEffect(() => {
    const root = viewport.current
    const marker = tail.current
    if (!root || !marker) return
    const observer = new IntersectionObserver(([entry]) => {
      setAwayFromBottom(!entry.isIntersecting)
    }, { root, rootMargin: `0px 0px ${bottomThreshold}px 0px` })
    observer.observe(marker)
    return () => observer.disconnect()
  }, [])

  const content = useRef<HTMLDivElement>(null)
  const positions = useRef(new Map<string, Position>())
  const current = useRef({ sessionId, syncVersion, prependVersion })
  const pendingAnchor = useRef<ReadingAnchor | null>(null)
  const restoredAnchor = useRef<RestoredAnchor | null>(null)

  useLayoutEffect(() => {
    const element = viewport.current
    if (!element) return
    const previous = current.current
    current.current = { sessionId, syncVersion, prependVersion }
    const saved = positions.current.get(sessionId)
    if (previous.sessionId !== sessionId) {
      pendingAnchor.current = null
      restoredAnchor.current = null
      if (saved?.anchor && !saved.followsLatest) {
        alignAnchor(element, saved.anchor)
        restoredAnchor.current = { ...saved.anchor, adjustedTop: element.scrollTop }
      } else {
        element.scrollTop = saved && !saved.followsLatest ? saved.top : element.scrollHeight
      }
    } else if (previous.syncVersion !== syncVersion) {
      pendingAnchor.current = null
      restoredAnchor.current = null
      element.scrollTop = element.scrollHeight
    } else if (previous.prependVersion !== prependVersion && pendingAnchor.current) {
      const anchor = pendingAnchor.current
      pendingAnchor.current = null
      alignAnchor(element, anchor)
      restoredAnchor.current = { ...anchor, adjustedTop: element.scrollTop }
    } else if (!restoredAnchor.current && (!saved || saved.followsLatest)) {
      element.scrollTop = element.scrollHeight
    }
    positions.current.set(sessionId, scrollPosition(element))
  }, [sessionId, messages, syncVersion, prependVersion])

  useLayoutEffect(() => {
    const element = viewport.current
    const list = content.current
    if (!element || !list) return
    const observer = new ResizeObserver(() => {
      const id = current.current.sessionId
      const anchor = restoredAnchor.current
      if (anchor && Math.abs(element.scrollTop - anchor.adjustedTop) <= 1) {
        alignAnchor(element, anchor)
        anchor.adjustedTop = element.scrollTop
        positions.current.set(id, scrollPosition(element))
      } else if (!anchor && positions.current.get(id)?.followsLatest) {
        element.scrollTop = element.scrollHeight
      }
    })
    observer.observe(list)
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  useLayoutEffect(() => {
    if (!cachedMessages) return
    for (const [id, position] of positions.current) {
      if (id === sessionId || cachedMessages[id]?.length) continue
      // 整个会话被淘汰时也需要保留可定位的锚点。这里没有消息正文或图片。
      if (position.anchor?.messageId === undefined) positions.current.delete(id)
    }
  }, [cachedMessages, sessionId])

  function rememberScroll() {
    const element = viewport.current
    if (!element) return
    const anchor = restoredAnchor.current
    if (anchor && Math.abs(element.scrollTop - anchor.adjustedTop) > 1) restoredAnchor.current = null
    positions.current.set(current.current.sessionId, scrollPosition(element))
  }

  function beforeResize() {
    const element = viewport.current
    if (!element || isFollowingLatest()) return
    restoredAnchor.current = { ...captureAnchor(element, false), adjustedTop: element.scrollTop }
  }

  function captureBeforePrepend() {
    const element = viewport.current
    if (!element || current.current.sessionId !== sessionId) return
    pendingAnchor.current = captureAnchor(element, true)
  }

  function rememberBeforeSwitch() {
    const element = viewport.current
    if (!element) return
    const position = scrollPosition(element)
    if (!position.followsLatest) {
      const anchor = captureAnchor(element, false)
      const row = messages.find((message) => message.id === anchor.id)
      anchor.messageId = row?.messageId
      anchor.turnId = row?.turnId
      anchor.role = row?.role
      position.anchor = anchor
    }
    positions.current.set(current.current.sessionId, position)
  }

  // 只保留阅读位置。消息被裁剪时通过 around 重新取页，不扩大消息缓存。
  function resumePoint(id: string): ReadingPoint | undefined {
    const anchor = positions.current.get(id)?.anchor
    if (anchor?.messageId === undefined || anchor.offset === undefined) return
    if (cachedMessages?.[id]?.some((message) => message.id === anchor.id)) return
    return { messageId: anchor.messageId, turnId: anchor.turnId, role: anchor.role, offset: anchor.offset }
  }

  function rememberWindow(point: ReadingPoint) {
    positions.current.set(sessionId, {
      top: 0, followsLatest: false,
      anchor: { ...point, height: 0, top: 0, compensateHeight: false },
    })
  }

  function stopRestoring() {
    restoredAnchor.current = null
  }

  /** 当前是否贴着最新（没有在读更早的内容）。自动同步只在这种情况下并入。 */
  function isFollowingLatest() {
    const element = viewport.current
    if (!element) return true
    return element.scrollHeight - element.clientHeight - element.scrollTop <= bottomThreshold
  }

  function scrollToLatest() {
    const element = viewport.current
    if (!element) return
    pendingAnchor.current = null
    restoredAnchor.current = null
    element.scrollTop = element.scrollHeight
    rememberScroll()
  }

  return { beforeResize, tail, awayFromBottom, resumePoint, rememberWindow, scrollToLatest, viewport, content, rememberScroll, rememberBeforeSwitch, captureBeforePrepend, stopRestoring, isFollowingLatest }
}
