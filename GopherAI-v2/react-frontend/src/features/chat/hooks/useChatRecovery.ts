import { progressUpdate } from '../utils/activeSteps'
import { confirmationDelay } from '../drafts/sendClaim'
import { expiredRecovery, observeRecovery, recoveryDelay, type RecoveryMetadata } from '../drafts/pendingRecovery'
import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { getChatResult, stopChat, type ChatResult } from '../api/chat'
import type { DraftStore } from '../drafts/store'
import { isDraft } from '../../sessions/useChatSessions'
import { belongsTo, isFinal, resultLabels } from '../utils/recoveryResult'
import { confirmStop } from '../utils/confirmStop'
import { finalTurnMessages, turnMessages, unconfirmedMessages, type ChatMessage } from '../utils/chatMessages'
import type { Task, taskIndex } from '../utils/chatTasks'
import { rememberedRequests, rememberRequest, recoverResult, saveSessionRecovery, sessionRecovery, waitForNetwork } from './chatRecovery'
import { watchProgress } from './chatProgress'

interface Options {
  storage: DraftStore
  ready: boolean
  notify: (origin: string, id: string, label: string) => void
  index: ReturnType<typeof taskIndex>
  active: RefObject<string>
  refresh: () => void
  bindSession: (origin: string, result: ChatResult) => void
  registerSession: (result: ChatResult, draftId?: string, open?: boolean) => void
  writeTurn: (sessionId: string, requestId: string, messages: ChatMessage[]) => void
}

// Recovery never resends the question. Each restored execution owns its controller.
export function useChatRecovery({ storage, ready, notify, index, active, refresh, bindSession, registerSession, writeTurn }: Options) {
  const commitFinal = useCallback((task: Task, target: string, result: ChatResult, messages: ChatMessage[]) => {
    writeTurn(target, task.requestId, messages)
    storage.finish(task.requestId, 'accepted', true, result.executionId)
    rememberRequest(task.requestId, false)
    notify(task.origin, result.sessionId, resultLabels[result.status])
  }, [writeTurn, storage, notify])

  const checks = useRef(new Map<string, AbortController>())
  const [paused, setPaused] = useState<string[]>([])
  const schedule = useRef<(id: string, manual?: boolean) => void>(() => {})
  const transfer = useRef<(result: ChatResult, task: Task, partial?: ChatMessage) => boolean>(() => false)
  const interacted = useRef(false)
  useEffect(() => {
    if (!ready) return
    const pendingChecks = checks.current
    const timers = new Map<string, number>()
    const waiting = new Map<string, { initial: boolean; manual: boolean }>()
    const observed = new Map<string, RecoveryMetadata>()
    let closed = false
    function showPaused(id: string, show: boolean) {
      setPaused(ids => ids.includes(id) === show ? ids : show ? [...ids, id] : ids.filter(value => value !== id))
    }
    function drain() {
      while (!closed && pendingChecks.size < 3 && waiting.size) {
        const [id, options] = waiting.entries().next().value!
        waiting.delete(id)
        void check(id, options.initial, options.manual)
      }
    }
    function queue(id: string, initial = false, manual = false) {
      if (closed || index.requests.has(id) || pendingChecks.has(id) || !storage.valid()) return
      if (manual || !waiting.has(id)) waiting.set(id, { initial, manual })
      drain()
    }
    function later(id: string, delay = 250, manual = false) {
      clearTimeout(timers.get(id))
      const current = storage.pending.get(id)
      timers.set(id, window.setTimeout(() => {
        timers.delete(id)
        if (storage.pending.get(id) === current) queue(id, false, manual)
      }, delay))
    }
    function clearCheck(id: string) {
      clearTimeout(timers.get(id))
      timers.delete(id)
      observed.delete(id)
      waiting.delete(id)
      showPaused(id, false)
    }
    const unsubscribe = storage.onSubmission(id => {
      clearCheck(id)
      pendingChecks.get(id)?.abort()
      pendingChecks.delete(id)
      later(id)
    })
    schedule.current = (id, manual) => later(id, 250, manual)

    function follow(result: ChatResult, existing?: Task, partial?: ChatMessage) {
      const { requestId, sessionId, executionId } = result
      if (!executionId || closed || !storage.valid()) return false
      const task: Task = existing ?? { requestId, executionId, controller: new AbortController(),
        origin: sessionId, destination: sessionId, label: result.question, stopping: false }
      if (existing ? !index.owns(task) || !belongsTo(task, result) : !index.start(task)) return false
      if (partial?.requestId !== requestId || partial.executionId !== executionId) partial = undefined
      const { controller } = task
      const owns = () => !closed && storage.valid() && index.owns(task)
      let latest = result
      let confirming = false

      function render() {
        const messages = turnMessages(latest, true)
        messages.push({ id: requestId + ':assistant', role: 'assistant', content: partial?.content ?? '', pending: true,
          requestId, executionId, turnId: latest.userMessageId, progress: latest.progress,
          activeSteps: latest.activeSteps, revision: latest.revision,
          taskPlan: messages[0]?.taskPlan ?? partial?.taskPlan, steps: latest.steps ?? partial?.steps })
        writeTurn(sessionId, requestId, messages)
      }
      function finish(snapshot?: ChatResult | null) {
        if (!owns()) return
        if (snapshot && belongsTo(task, snapshot) && isFinal(snapshot)) {
          commitFinal(task, sessionId, snapshot, finalTurnMessages(snapshot, partial, true))
        } else {
          const [question] = turnMessages(latest, true)
          writeTurn(sessionId, requestId, unconfirmedMessages(question, partial))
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
          const live = progressUpdate(latest, value)
          if (!live) return
          latest = { ...latest, ...live }
          render()
        }, () => void confirm(false))
      return true
    }
    transfer.current = follow
    async function check(id: string, initial: boolean, manual: boolean) {
      if (closed || index.requests.has(id) || pendingChecks.has(id) || !storage.valid()) return
      const control = new AbortController()
      pendingChecks.set(id, control)
      const item = storage.pending.get(id)
      const current = () => !closed && !control.signal.aborted && storage.valid() &&
        !index.requests.has(id) && storage.pending.get(id) === item
      try {
        async function readState() {
          if (!item) return
          const snapshot = await storage.recoveryState(item)
          if (snapshot?.kind === 'released' && !closed && storage.valid() && !storage.pending.has(id)) {
            clearCheck(id)
            rememberRequest(id, false)
          }
          return snapshot
        }
        const state = await readState()
        if (!current() || (item && !state)) return
        const queryOnly = !item || state?.kind === 'queryOnly'
        const cached = sessionRecovery(id)
        const matching = !item || (cached?.executionId === item.executionId && cached?.submittedAt === item.submittedAt)
        const meta = state?.recovery ?? observed.get(id) ?? (matching ? cached : undefined)
        if (queryOnly && meta && !item && expiredRecovery(meta, Date.now())) {
          clearCheck(id)
          rememberRequest(id, false)
          return
        }
        if (queryOnly && !manual) {
          const delay = recoveryDelay(meta, Date.now())
          if (delay === Infinity) { showPaused(id, true); return }
          if (delay > 0) { later(id, delay); return }
        }
        // A detached request gets one GET per window. Only a matching original
        // draft may use the longer confirmation sequence and enable redelivery.
        let result: ChatResult | null
        const signal = AbortSignal.any([control.signal, AbortSignal.timeout(12000)])
        let unavailable = false
        try {
          result = await getChatResult(id, AbortSignal.any([signal, AbortSignal.timeout(5000)]))
          if (!result && !queryOnly) result = await recoverResult(id, signal)
        } catch {
          if (!queryOnly || !current()) return
          unavailable = true
          result = null
        }
        if (!current()) return
        // A GET may be older than a retry registered by a different tab while
        // the request was in flight. Recheck before binding a session or writing UI.
        if (item) {
          const latest = await readState()
          if (!latest || !current()) return
          if (!result && latest.kind !== state?.kind) {
            later(id)
            return
          }
        }
        const origin = item?.sessionKey
        if (!result) {
          if (queryOnly) {
            const now = Date.now()
            const saved = item && await storage.observe(item, !unavailable, now)
            if (closed || !storage.valid() || control.signal.aborted || (!saved && !current())) return
            const next = saved ?? observeRecovery(meta, !unavailable, now)
            observed.set(id, next)
            saveSessionRecovery(id, { ...next, executionId: item?.executionId, submittedAt: item?.submittedAt })
            showPaused(id, unavailable || next.pausedAt !== undefined)
            if (next.pausedAt === undefined && !unavailable) later(id, recoveryDelay(next, now))
          } else if (item && state?.kind === 'recoverable') {
            const delay = confirmationDelay(item, Date.now())
            if (delay > 0) later(id, delay)
            else if (await storage.transition(item, 'resendable')) writeTurn(item.sessionKey, id, [])
          }
          return
        }
        if (item && !isDraft(item.sessionKey) && item.sessionKey !== result.sessionId) return
        const processing = result.status === 'processing'
        if (!result.executionId || (!processing && !isFinal(result))) {
          showPaused(id, true)
          return
        }
        if (processing && index.sessions.has(result.sessionId)) return
        const changed = item && item.executionId !== result.executionId
        // A retry POST can still be in transit while GET returns the older execution.
        if (changed && !item.draftRevision && !item.accepted &&
          (item.expectedExecutionId === undefined || result.executionId === item.expectedExecutionId)) {
          showPaused(id, true)
          return
        }
        const bind = !changed && origin && isDraft(origin) && !index.sessions.has(origin) && active.current === origin &&
          (!storage.snapshot().drafts[origin] || storage.snapshot().drafts[origin].revision === item?.draftRevision)
        if (bind) bindSession(origin, result)
        else registerSession(result, undefined, initial && !interacted.current && !storage.snapshot().drafts[active.current])
        if (!processing) writeTurn(result.sessionId, id, turnMessages(result, true))
        else if (!follow(result)) {
          if (current() && !index.sessions.has(result.sessionId)) {
            writeTurn(result.sessionId, id, turnMessages(result, true))
            showPaused(id, true)
          }
          return
        }
        storage.finish(id, 'accepted', Boolean(changed) || !processing, item?.executionId ?? result.executionId)
        clearCheck(id)
        rememberRequest(id, processing)
      } catch {
        // A failed local transaction cannot authorize delivery or erase the request.
        if (current()) showPaused(id, true)
      } finally {
        if (pendingChecks.get(id) === control) pendingChecks.delete(id)
        drain()
      }
    }
    function resume(initial = false) {
      const ids = new Set([...storage.pending.keys(), ...rememberedRequests()])
      for (const id of ids) {
        queue(id, initial)
        initial = false
      }
    }
    const online = () => resume()
    window.addEventListener('online', online)
    void resume(true)
    return () => {
      closed = true
      schedule.current = () => {}
      transfer.current = () => false
      window.removeEventListener('online', online)
      unsubscribe()
      for (const timer of timers.values()) clearTimeout(timer)
      for (const control of pendingChecks.values()) control.abort()
      pendingChecks.clear()
      index.clear()
    }
  }, [ready, active, commitFinal, refresh, registerSession, bindSession, writeTurn, storage, index])
  return {
    commitFinal,
    transferToRecovery: (result: ChatResult, task: Task, partial?: ChatMessage) => transfer.current(result, task, partial),
    paused,
    checkLater: (id: string) => schedule.current(id),
    manualCheck: (id: string) => schedule.current(id, true),
    invalidate: (id: string) => {
      interacted.current = true
      checks.current.get(id)?.abort()
      checks.current.delete(id)
    },
  }
}
