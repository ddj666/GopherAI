import { useEffect, useState } from 'react'
import type { ChatProgressState } from '../api/chat'

export function ChatProgress({ progress }: { progress?: ChatProgressState }) {
  const [visible, setVisible] = useState<ChatProgressState>()
  useEffect(() => {
    const timer = window.setTimeout(() => setVisible(progress), 180)
    return () => window.clearTimeout(timer)
  }, [progress])
  const current = !progress || visible?.requestId === progress.requestId ? visible : undefined
  return (
    <p className="turn-status-text" role="status">
      <span className="turn-status-dot" aria-hidden="true" />
      {current?.message ?? '正在准备回答'}…
    </p>
  )
}
