import { useEffect, useRef, useState } from 'react'
import { searchChatHistory, type ChatSearchItem } from './api/search'
import { apiErrorMessage } from '../../shared/api/client'

export function useChatSearch() {
  const [query, setQuery] = useState('')
  const [retry, setRetry] = useState(0)
  const [items, setItems] = useState<ChatSearchItem[]>([])
  const [nextBefore, setNextBefore] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const request = useRef<AbortController | null>(null)
  const [composing, setComposing] = useState(false)
  const keyword = query.trim()

  useEffect(() => {
    if (!keyword || composing) return
    const controller = new AbortController()
    request.current = controller
    const timer = window.setTimeout(async () => {
      try {
        const page = await searchChatHistory(keyword, controller.signal)
        if (controller.signal.aborted) return
        setItems(page.items)
        setNextBefore(page.nextBefore)
      } catch (failure) {
        if (!controller.signal.aborted) setError(apiErrorMessage(failure, '搜索失败，请重试'))
      } finally {
        if (!controller.signal.aborted) {
          request.current = null
          setLoading(false)
        }
      }
    }, 300)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
      request.current?.abort()
      request.current = null
    }
  }, [keyword, retry, composing])

  function changeQuery(value: string) {
    if (value.trim() !== keyword) {
      request.current?.abort()
      setItems([])
      setNextBefore(null)
      setError('')
      setLoading(Boolean(value.trim()))
    }
    setQuery(value)
  }

  function retrySearch() {
    setError('')
    setLoading(true)
    setRetry((count) => count + 1)
  }

  async function loadMore() {
    if (!nextBefore || request.current) return
    const controller = new AbortController()
    request.current = controller
    setLoading(true)
    setError('')
    try {
      const page = await searchChatHistory(keyword, controller.signal, nextBefore)
      if (controller.signal.aborted) return
      setItems((current) => [...new Map([...current, ...page.items].map((item) => [
        item.sessionId + ':' + (item.messageId ?? 'title'), item,
      ])).values()])
      setNextBefore(page.nextBefore)
    } catch (failure) {
      if (!controller.signal.aborted) setError(apiErrorMessage(failure, '更多结果加载失败，请重试'))
    } finally {
      if (!controller.signal.aborted) {
        request.current = null
        setLoading(false)
      }
    }
  }

  return { query, keyword, setComposing, changeQuery, items, loading, error, nextBefore, loadMore, retrySearch }
}
