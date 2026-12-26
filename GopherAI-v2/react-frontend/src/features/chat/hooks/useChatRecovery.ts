import { useEffect, useRef, type RefObject } from 'react'
import { getChatResult, stopChat, type ChatResult } from '../api/chat'
import type { DraftStore } from '../drafts/store'
import { isDraft } from '../../sessions/useChatSessions'
import { belongsTo, isFinal, resultLabels } from '../utils/recoveryResult'
import { confirmStop } from '../utils/confirmStop'
import { turnMessages, type ChatMessage } from '../utils/chatMessages'
import type { Task, taskIndex } from '../utils/chatTasks'
import { rememberedRequests, rememberRequest, recoverResult, waitForNetwork } from './chatRecovery'
import { watchProgress } from './chatProgress'

interface Options {
  storage: DraftStore
  ready: boolean
  notify: (origin: string, id: string, label: string) => void
  index: ReturnType<typeof taskIndex>
  active: RefObject<string>
  refresh: () => void
  bindSession: (origin: string, result: ChatResult) => void
  restoreTurn: (result: ChatResult, open: boolean) => void
  writeTurn: (sessionId: string, requestId: string, messages: ChatMessage[]) => void
}

// Recovery never resends the question. Each restored execution owns its controller.
export function useChatRecovery({ storage, ready, notify, index, active, refresh, bindSession, restoreTurn, writeTurn }: Options) {
  const checks = useRef(new Map<string, AbortController>())
  const schedule = useRef<(id: string) => void>(() => {})
  const transfer = useRef<(result: ChatResult, task: Task, partial?: ChatMessage) => boolean>(() => false)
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

    function follow(result: ChatResult, existing?: Task, partial?: ChatMessage) {
      const { requestId, sessionId, executionId } = result
      if (!executionId || closed || !storage.valid()) return false
      const task: Task = existing ?? { requestId, executionId, controller: new AbortController(),
        marker: Symbol(), origin: sessionId, destination: sessionId, label: result.question, stopping: false }
      if (existing ? !index.owns(task) || !belongsTo(task, result) : !index.start(task)) return false
      const { controller } = task
      const owns = () => !closed && storage.valid() && index.owns(task)
      let latest = result
      let confirming = false

      function render() {
        const messages = turnMessages(latest, true)
        messages.push({ id: requestId + ':assistant', role: 'assistant', content: partial?.content ?? '', pending: true,
          requestId, turnId: latest.userMessageId, progress: latest.progress,
          taskPlan: messages[0]?.taskPlan, steps: latest.steps })
        writeTurn(sessionId, requestId, messages)
      }
      function finish(snapshot?: ChatResult | null) {
        if (!owns()) return
        if (snapshot && belongsTo(task, snapshot) && isFinal(snapshot)) {
          const messages = turnMessages(snapshot, true)
          if (!snapshot.replyId && partial?.content) {
            messages.push({ ...partial, pending: false, status: snapshot.status })
          }
          writeTurn(sessionId, requestId, messages)
          storage.finish(requestId, 'accepted', true, executionId)
          rememberRequest(requestId, false)
          notify(task.origin, sessionId, resultLabels[snapshot.status])
        } else {
          const [question] = turnMessages(latest, true)
          writeTurn(sessionId, requestId, [{ ...question, status: 'unknown' }])
          rememberRequest(requestId, true)
        }
        index.release(task)
        controller.abort()
        refresh()
      }
      async function confirm(stop: boolean) {
        if (confirming || !owns()) return
        confirming = true
        stopWatching()
        task.stop = undefined
        task.stopping = stop
        refresh()
        const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(12000)])
        try {
          const snapshot = stop
            ? await confirmStop(task.executionId, () => stopChat(requestId, task.executionId, signal),
              () => getChatResult(requestId, signal), signal, waitForNetwork)
            : await recoverResult(requestId, signal)
          finish(snapshot)
        } catch {
          finish()
        }
      }
      task.stopping = false
      task.stop = () => void confirm(true)
      render()
      refresh()
      const stopWatching = watchProgress(requestId, executionId, controller.signal, () => active.current === sessionId,
        (value, changed) => {
          if (!owns() || !changed || confirming || value.sessionId !== sessionId) return
          if (value.stopping && !task.stopping) { task.stopping = true; refresh() }
          if (value.statusOnly) return
          latest = { ...latest, progress: value.progress, steps: value.steps, taskPlan: value.taskPlan }
          render()
        }, () => void confirm(false))
      return true
    }
    transfer.current = follow
    async function check(id: string, initial = false) {
      if (closed || index.requests.has(id) || pendingChecks.has(id) || !storage.valid()) return
      const control = new AbortController()
      pendingChecks.set(id, control)
      try {
        const signal = AbortSignal.any([control.signal, AbortSignal.timeout(12000)])
        const result = await getChatResult(id, AbortSignal.any([signal, AbortSignal.timeout(5000)]))
          ?? await recoverResult(id, signal)
        if (closed || signal.aborted || !storage.valid() || index.requests.has(id)) return
        const item = storage.pending.get(id)
        const origin = item?.sessionKey
        if (!result) {
          // Only repeated, successful not-found responses can establish an unsaved send.
          if (item?.draftRevision && storage.snapshot().drafts[item.sessionKey]?.revision === item.draftRevision) {
            storage.finish(id, 'unsaved', true, item.executionId)
            rememberRequest(id, false)
          }
          return
        }
        if (item && (item.executionId !== result.executionId ||
          (!isDraft(item.sessionKey) && item.sessionKey !== result.sessionId))) return
        const processing = result.status === 'processing'
        if (processing ? !result.executionId : !isFinal(result)) return
        if (processing && index.sessions.has(result.sessionId)) return
        const bind = origin && isDraft(origin) && !index.sessions.has(origin) && active.current === origin &&
          (!storage.snapshot().drafts[origin] || storage.snapshot().drafts[origin].revision === item?.draftRevision)
        if (bind) {
          bindSession(origin, result)
          writeTurn(result.sessionId, id, turnMessages(result, true))
        } else {
          restoreTurn(result, initial && !interacted.current && !storage.snapshot().drafts[active.current])
        }
        if (processing && !follow(result)) return
        storage.finish(id, 'accepted', !processing, result.executionId)
        rememberRequest(id, processing)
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
      transfer.current = () => false
      window.removeEventListener('online', online)
      for (const timer of timers) clearTimeout(timer)
      for (const control of pendingChecks.values()) control.abort()
      pendingChecks.clear()
      index.clear()
    }
  }, [ready, active, notify, refresh, restoreTurn, bindSession, writeTurn, storage, index])
  return {
    transferToRecovery: (result: ChatResult, task: Task, partial?: ChatMessage) => transfer.current(result, task, partial),
    checkLater: (id: string) => schedule.current(id),
    invalidate: (id: string) => {
      interacted.current = true
      checks.current.get(id)?.abort()
      checks.current.delete(id)
    },
  }
}
