export interface DraftEvent {
  type: 'accepted' | 'cleared' | 'submitted'
  key: string
  revision: string
  requestId?: string
}

// The channel is only a hint. The shared database decides who can submit.
export function draftChannel(owner: string, onEvent: (message: DraftEvent) => void) {
  try {
    const bus = new BroadcastChannel('gopherai:drafts:' + owner)
    bus.onmessage = event => {
      const value = event.data
      if (value && typeof value.key === 'string' && typeof value.revision === 'string') onEvent(value)
    }
    return { post: (event: DraftEvent) => bus.postMessage(event), close: () => bus.close() }
  } catch {
    return undefined
  }
}
