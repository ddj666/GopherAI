import type { ChatProgressState } from '../api/chat'

export function ChatProgress({ progress }: { progress?: ChatProgressState }) {
  return (
    <p className="turn-status-text" role="status">
      <span className="turn-status-dot" aria-hidden="true" />
      {progress?.message ?? '正在准备回答'}…
    </p>
  )
}
