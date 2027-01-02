import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { taskIndex } from '../utils/chatTasks'

export function useChatTasks(activeId: string) {
  const [index] = useState(taskIndex)
  const active = useRef(activeId)
  const [tasks, setTasks] = useState(new Map(index.sessions))
  const [unread, setUnread] = useState<Record<string, string>>({})
  const refresh = useCallback(() => setTasks(new Map(index.sessions)), [index])
  useLayoutEffect(() => {
    active.current = activeId
  }, [activeId])
  function markRead(id: string) {
    setUnread(items => {
      if (!items[id]) return items
      const next = { ...items }
      delete next[id]
      return next
    })
  }
  const notify = useCallback((origin: string, id: string, status: string) => {
    if (active.current !== origin && active.current !== id) {
      setUnread(items => ({ ...items, [id]: status }))
    }
  }, [active])
  const current = tasks.get(activeId)
  return { tasks, index, markRead, active, refresh, unread, notify,
    canStop: Boolean(current?.stop), stopping: Boolean(current?.stopping),
    stop: () => index.sessions.get(activeId)?.stop?.(),
  }
}
