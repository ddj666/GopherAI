import { useEffect, useRef, type RefObject } from 'react'
import { getChatResult, stopChat, type ChatResult } from '../api/chat'
import type { DraftStore } from '../drafts/store'
import { isDraft } from '../../sessions/useChatSessions'
import { confirmStop } from '../utils/confirmStop'
import { turnMessages, type ChatMessage } from '../utils/chatMessages'
import type { Task, taskIndex } from '../utils/chatTasks'
import { rememberedRequests, rememberRequest, recoverResult, waitForNetwork } from './chatRecovery'
import { watchProgress } from './chatProgress'

interface Options {
  storage: DraftStore
  ready: boolean
  index: ReturnType<typeof taskIndex>
  active: RefObject<string>
  refresh: () => void
  bindSession: (origin: string, result: ChatResult) => void
  restoreTurn: (result: ChatResult, open: boolean) => void
  writeTurn: (sessionId: string, requestId: string, messages: ChatMessage[]) => void
}

// Recovery never resends the question. Each restored execution owns its controller.
export function useChatRecovery({ storage, ready, index, active, refresh, bindSession, restoreTurn, writeTurn }: Options) {
  const checks = useRef(new Map<string, AbortController>())
  const schedule = useRef<(id: string) => void>(() => {})
  const interacted = useRef(false)
  useEffect(() => {
    if (!ready) return
    const pendingChecks = checks.current
    const timers = new Set<number>()
    let closed = false
    function later(id: string) {
      const timer = window.setTimeout(() => {
        timers.delete(timer)
        void check(id)
      }, 250)
      timers.add(timer)
    }
    schedule.current = later

    function follow(result: ChatResult) {
      const { requestId, sessionId, executionId } = result
      if (!executionId) return
      const controller = new AbortController()
      const task: Task = { requestId, executionId, controller, marker: Symbol(), origin: sessionId,
        destination: sessionId, label: result.question, stopping: false }
      if (!index.start(task)) return
      function render(snapshot: ChatResult) {
        const messages = turnMessages(snapshot, true)
        messages.push({ id: requestId + ':assistant', role: 'assistant', content: '', pending: true,
          requestId, turnId: snapshot.userMessageId, progress: snapshot.progress,
          taskPlan: messages[0]?.taskPlan, steps: snapshot.steps })
        writeTurn(sessionId, requestId, messages)
      }
      render(result)
      function confirm() {
        if (!index.owns(task)) return
        index.release(task)
        controller.abort()
        refresh()
        later(requestId)
      }
      task.stop = () => {
        if (task.stopping || !index.owns(task)) return
        task.stopping = true
        refresh()
        const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(12000)])
        void confirmStop(executionId, () => stopChat(requestId, executionId, signal),
          () => getChatResult(requestId, signal), signal, waitForNetwork).then(confirm, confirm)
      }
      refresh()
      watchProgress(requestId, executionId, controller.signal, () => active.current === sessionId,
        (value, changed) => {
          if (!index.owns(task) || !changed || task.stopping) return
          render({ ...result, progress: value.progress, steps: value.steps, taskPlan: value.taskPlan })
        }, confirm)
    }
    async function check(id: string, initial = false) {
      if (closed || index.requests.has(id) || pendingChecks.has(id) || !storage.valid()) return
      const control = new AbortController()
      pendingChecks.set(id, control)
      try {
        const result = await getChatResult(id, AbortSignal.any([control.signal, AbortSignal.timeout(5000)]))
          ?? await recoverResult(id, control.signal)
        if (closed || control.signal.aborted || !storage.valid()) return
        const item = storage.pending.get(id)
        storage.finish(id, result ? 'accepted' : 'unsaved', result?.status !== 'processing')
        rememberRequest(id, result?.status === 'processing')
        if (!result || index.sessions.has(result.sessionId)) return
        const origin = item?.sessionKey
        if (origin && isDraft(origin) && !index.sessions.has(origin) && active.current === origin) {
          bindSession(origin, result)
          writeTurn(result.sessionId, id, turnMessages(result, true))
        } else restoreTurn(result, initial && !interacted.current && !storage.snapshot().drafts[active.current])
        if (result.status === 'processing') follow(result)
      } catch {
        // Keep the original ID for an explicit check or the next online event.
      } finally {
        if (pendingChecks.get(id) === control) pendingChecks.delete(id)
      }
    }
    async function resume(initial = false) {
      const ids = [...new Set([...storage.pending.keys(), ...rememberedRequests()])]
      for (let i = 0; !closed && i < ids.length; i += 3) {
        await Promise.all(ids.slice(i, i + 3).map((id, n) => check(id, initial && i + n === 0)))
      }
    }
    const online = () => { void resume() }
    window.addEventListener('online', online)
    void resume(true)
    return () => {
      closed = true
      schedule.current = () => {}
      window.removeEventListener('online', online)
      for (const timer of timers) clearTimeout(timer)
      for (const control of pendingChecks.values()) control.abort()
      pendingChecks.clear()
      index.clear()
    }
  }, [ready, active, refresh, restoreTurn, bindSession, writeTurn, storage, index])
  return {
    checkLater: (id: string) => schedule.current(id),
    invalidate: (id: string) => {
      interacted.current = true
      checks.current.get(id)?.abort()
      checks.current.delete(id)
    },
  }
}
