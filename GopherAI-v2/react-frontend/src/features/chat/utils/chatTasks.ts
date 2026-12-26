export interface Task {
  requestId: string
  executionId: string
  origin: string
  destination: string
  label: string
  controller: AbortController
  marker: symbol
  stopping: boolean
  stop?: () => void
}

// Take the slot synchronously, including the interval before React renders.
export function taskIndex() {
  const requests = new Map<string, Task>()
  const sessions = new Map<string, Task>()
  function owns(task: Task) {
    return requests.get(task.requestId) === task && !task.controller.signal.aborted
  }
  return {
    requests, sessions, owns,
    start(task: Task) {
      if (sessions.has(task.origin) || requests.has(task.requestId)) return false
      requests.set(task.requestId, task)
      sessions.set(task.origin, task)
      return true
    },
    bind(task: Task, id: string) {
      if (!owns(task) || (sessions.has(id) && sessions.get(id) !== task)) return false
      task.destination = id
      sessions.set(id, task)
      return true
    },
    release(task: Task) {
      if (requests.get(task.requestId) !== task) return
      requests.delete(task.requestId)
      for (const id of [task.origin, task.destination]) {
        if (sessions.get(id) === task) sessions.delete(id)
      }
    },
    clear() {
      for (const task of requests.values()) task.controller.abort()
      requests.clear()
      sessions.clear()
    },
  }
}
