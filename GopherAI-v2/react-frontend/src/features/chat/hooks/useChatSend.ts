import { useCallback, useEffect, useRef, useState } from 'react'
import {
  getChatResult, sendChat, sendStreamingChat, stopChat, type ChatRequest, type ChatResult,
} from '../api/chat'
import { uploadChatImage } from '../../images/api/images'
import { confirmStop } from '../utils/confirmStop'
import { apiIssue } from '../../../shared/api/client'
import type { DocumentScopeRequest } from '../../documents/api/documents'
import { validTasks, turnMessages, type ChatMessage } from '../utils/chatMessages'
import { isDraft } from '../../sessions/useChatSessions'

const storageKey = 'gopherai:pending-chat-requests'

export function clearPendingChatRequests() {
  try {
    sessionStorage.removeItem(storageKey)
  } catch {
    // Storage may be unavailable.
  }
}

function rememberedRequests(): string[] {
  try {
    const items: unknown = JSON.parse(sessionStorage.getItem(storageKey) ?? '[]')
    return Array.isArray(items) ? items.filter((id): id is string => typeof id === 'string') : []
  } catch {
    return []
  }
}

function rememberRequest(requestId: string, pending: boolean) {
  const ids = new Set(rememberedRequests())
  if (pending) ids.add(requestId)
  else ids.delete(requestId)
  try {
    sessionStorage.setItem(storageKey, JSON.stringify([...ids]))
  } catch {
    // The session list still provides recovery when browser storage is unavailable.
  }
}

// 恢复只读原请求。网络恢复时提前结束等待，不自动重发问题。
function waitForNetwork(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    const timer = window.setTimeout(finish, ms)
    function finish() {
      window.clearTimeout(timer)
      window.removeEventListener('online', finish)
      signal.removeEventListener('abort', finish)
      resolve()
    }
    window.addEventListener('online', finish)
    signal.addEventListener('abort', finish)
  })
}

async function recoverResult(id: string, signal: AbortSignal) {
  const delays = [0, 800, 1600, 3200]
  for (const [index, delay] of delays.entries()) {
    const last = index === delays.length - 1
    signal.throwIfAborted()
    if (delay) await waitForNetwork(delay, signal)
    signal.throwIfAborted()
    try {
      const result = await getChatResult(id, AbortSignal.any([signal, AbortSignal.timeout(4000)]))
      if (result && result.status !== 'processing') return result
      if (last) return result
    } catch (error) {
      if (signal.aborted || last) throw error
    }
  }
  throw new Error('发送结果待确认')
}

interface SendNotice {
  text: string
  kind?: 'upload' | 'documents' | 'image' | 'busy' | 'uncertain'
}

interface SendCallbacks {
  activeId: string
  isSyncing: (sessionId: string) => boolean
  bindSession: (origin: string, result: ChatResult) => void
  writeTurn: (sessionId: string, requestId: string, messages: ChatMessage[]) => void
  restoreTurn: (result: ChatResult, openSession: boolean) => void
}

interface Attempt {
  requestId: string
  controller: AbortController
  marker: symbol
  stop?: () => void
}

export function useChatSend({ activeId, isSyncing, bindSession, writeTurn, restoreTurn }: SendCallbacks) {
  const [pendingId, setPendingId] = useState<string | null>(null)
  const [canStop, setCanStop] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [errors, setErrors] = useState<Record<string, SendNotice | undefined>>({})
  const inFlight = useRef<Attempt | null>(null)
  const attempts = useRef(new Map<string, symbol>())
  const startedSending = useRef(false)
  const pendingDrafts = useRef(new Map<string, string>())
  const recovering = useRef(new Set<string>())

  useEffect(() => {
    const controller = new AbortController()
    const pendingChecks = recovering.current
    async function recoverRequests(open = false) {
      for (const requestId of rememberedRequests()) {
        if (controller.signal.aborted) return
        if (inFlight.current?.requestId === requestId || recovering.current.has(requestId)) continue
        recovering.current.add(requestId)
        const marker = attempts.current.get(requestId)
        try {
          const result = await recoverResult(requestId, controller.signal)
          if (controller.signal.aborted) return
          if (attempts.current.get(requestId) !== marker) continue
          rememberRequest(requestId, result?.status === 'processing')
          const draft = pendingDrafts.current.get(requestId)
          if (draft && result) {
            bindSession(draft, result)
            writeTurn(result.sessionId, requestId, turnMessages(result, true))
            pendingDrafts.current.delete(requestId)
          } else if (result) restoreTurn(result, open && !startedSending.current)
          else pendingDrafts.current.delete(requestId)
        } catch {
          // 保留编号，下次联网再核对。
        } finally {
          if (!controller.signal.aborted) {
            recovering.current.delete(requestId)
            attempts.current.delete(requestId)
          }
        }
      }
    }

    const onOnline = () => { void recoverRequests() }
    window.addEventListener('online', onOnline)
    void recoverRequests(true)
    return () => {
      window.removeEventListener('online', onOnline)
      controller.abort()
      pendingChecks.clear()
      inFlight.current?.controller.abort()
      inFlight.current = null
    }
  }, [restoreTurn, bindSession, writeTurn])

  function setError(sessionId: string, text: string, kind?: SendNotice['kind']) {
    setErrors((items) => ({ ...items, [sessionId]: text ? { text, kind } : undefined }))
  }

  async function runSend(
    question: string, streaming: boolean, image?: File, previous?: ChatMessage, scope?: DocumentScopeRequest,
  ) {
    const origin = activeId
    if (!question.trim() || inFlight.current || isSyncing(origin)) return false

    startedSending.current = true
    const requestId = previous?.requestId ?? crypto.randomUUID()
    const controller = new AbortController()
    const attempt: Attempt = { requestId, controller, marker: Symbol() }
    if (recovering.current.has(requestId)) attempts.current.set(requestId, attempt.marker)
    inFlight.current = attempt
    const isCurrent = () => inFlight.current === attempt && !controller.signal.aborted

    let destination = origin
    let stoppingAttempt = false
    let settled = false
    let pollingTimer: ReturnType<typeof setTimeout> | undefined
    // 停止接口可能先确认终态。届时只结束本轮传输和轮询，仍由 finally 释放发送锁。
    const delivery = new AbortController()
    const deliverySignal = AbortSignal.any([controller.signal, delivery.signal])
    const request: ChatRequest = {
      modelType: 'auto',
      requestId,
      executionId: crypto.randomUUID(),
      question: question.trim(),
      sessionId: isDraft(origin) ? undefined : origin,
      imageId: previous?.imageId,
      documentScope: isDraft(origin) ? previous?.documentScope ?? scope : undefined,
    }

    const userMessage: ChatMessage = {
      id: requestId + ':user', role: 'user', requestId, content: request.question, imageId: request.imageId,
      messageId: previous?.messageId, turnId: previous?.turnId,
      imageWidth: previous?.imageWidth, imageHeight: previous?.imageHeight,
      documentScope: request.documentScope,
    }
    const reply: ChatMessage = {
      id: requestId + ':assistant', role: 'assistant', requestId, content: '', pending: true,
      turnId: userMessage.turnId,
    }

    function updatePlan(plan: ChatMessage['taskPlan']) {
      if (!plan || plan.schemaVersion !== 1 || plan.executionId !== request.executionId ||
        !Number.isSafeInteger(plan.sequence) || !Number.isSafeInteger(plan.planVersion) || typeof plan.status !== 'string' ||
        !validTasks(plan.tasks) || settled) return false
      const current = reply.taskPlan
      if (current && (plan.sequence <= current.sequence || plan.planVersion < current.planVersion)) return false
      reply.taskPlan = plan
      return true
    }

    // 正文逐段收齐，仅合并写入页面的次数。每次发送单独持有帧编号。
    let frame: number | undefined
    function cancelFrame() {
      if (frame === undefined) return
      cancelAnimationFrame(frame)
      frame = undefined
    }

    function flushFrame() {
      if (frame !== undefined && isCurrent() && !settled) publish()
      else cancelFrame()
    }

    function publish() {
      cancelFrame()
      writeTurn(origin, requestId, [{ ...userMessage }, { ...reply }])
    }

    function register(result: ChatResult) {
      if (!isDraft(origin) && result.sessionId !== origin) throw new Error('收到的会话编号有误')
      pendingDrafts.current.delete(requestId)
      if (destination !== result.sessionId) {
        destination = result.sessionId
        setPendingId(destination)
      }
      bindSession(origin, result)
    }

    function showUnconfirmed(status: 'unknown' | 'unsaved', error?: string) {
      const messages: ChatMessage[] = [{ ...userMessage, status, error }]
      if (reply.content) messages.push({ ...reply, pending: false, status })
      writeTurn(origin, requestId, messages)
    }

    function applyResult(result: ChatResult, recovered: boolean) {
      if (settled) return
      settled = result.status !== 'processing'
      if (settled) {
        setError(destination, '')
        setCanStop(false)
        attempt.stop = undefined
      }
      delivery.abort()
      register(result)
      const messages = turnMessages(result, recovered)
      if (!result.replyId && reply.content && result.status !== 'completed') {
        messages.push({ ...reply, taskPlan: messages[0]?.taskPlan, pending: false, status: result.status })
      }
      writeTurn(origin, requestId, messages)
      rememberRequest(requestId, result.status === 'processing')
    }

    async function pollProgress() {
      if (!isCurrent() || deliverySignal.aborted) return
      try {
        if (!stoppingAttempt) {
          const snapshot = await getChatResult(requestId, AbortSignal.any([
            deliverySignal, AbortSignal.timeout(5000),
          ]))
          if (!isCurrent() || deliverySignal.aborted) return
          if (snapshot && !stoppingAttempt &&
              (!snapshot.executionId || snapshot.executionId === request.executionId)) {
            if (snapshot.status !== 'processing') return
            const changed = updatePlan(snapshot.taskPlan) || snapshot.progress?.stepId !== reply.progress?.stepId ||
              (snapshot.steps?.length ?? 0) !== (reply.steps?.length ?? 0)
            if (changed) {
              reply.progress = snapshot.progress
              reply.steps = snapshot.steps
              publish()
            }
          }
        }
      } catch {
        // Progress is optional while the send request is still awaiting its answer.
      }
      if (isCurrent() && !deliverySignal.aborted) pollingTimer = setTimeout(pollProgress, 1000)
    }

    async function stopAttempt() {
      flushFrame()
      stoppingAttempt = true
      setStopping(true)
      const signal = AbortSignal.any([controller.signal, delivery.signal, AbortSignal.timeout(12000)])
      try {
        const result = await confirmStop(request.executionId,
          () => stopChat(requestId, request.executionId, signal),
          () => getChatResult(requestId, signal), signal, waitForNetwork)
        if (!isCurrent() || settled || delivery.signal.aborted) return
        if (result) {
          applyResult(result, Boolean(previous))
          return
        }
        settled = true
        if (isDraft(destination)) pendingDrafts.current.set(requestId, destination)
        delivery.abort()
        showUnconfirmed('unknown', '停止结果待确认，请检查发送结果。')
        rememberRequest(requestId, true)
        setError(destination, '停止结果待确认，请检查发送结果。')
      } finally {
        if (isCurrent()) {
          stoppingAttempt = false
          setStopping(false)
        }
      }
    }

    setPendingId(origin)
    setError(origin, '')
    let sent = false
    try {
      if (previous) {
        const saved = await getChatResult(requestId, controller.signal)
        if (!isCurrent()) return false
        const canRetry = saved && saved.status === previous.status &&
          (saved.status === 'failed' || saved.status === 'stopped')
        if (saved && !canRetry) {
          applyResult(saved, true)
          return true
        }
        if (saved) {
          register(saved)
          request.sessionId = saved.sessionId
          request.question = saved.question
          request.imageId = saved.imageId
          request.retry = true
          request.documentScope = undefined
          userMessage.content = saved.question
          userMessage.imageId = saved.imageId
          userMessage.imageWidth = saved.imageWidth
          userMessage.imageHeight = saved.imageHeight
          userMessage.messageId = saved.userMessageId
          userMessage.turnId = saved.userMessageId
          userMessage.documentScope = undefined
          reply.turnId = saved.userMessageId
        } else if (previous.status !== 'unsaved') {
          writeTurn(origin, requestId, [{ ...userMessage, status: 'unsaved', error: '服务器还没有保存这条消息。' }])
          rememberRequest(requestId, false)
          return true
        }
      }

      publish()
      if (image) {
        const uploaded = await uploadChatImage(image, controller.signal)
        if (!isCurrent()) return false
        request.imageId = uploaded.imageId
        Object.assign(userMessage, uploaded)
        publish()
      }

      rememberRequest(requestId, true)
      sent = true
      setCanStop(true)
      attempt.stop = () => {
        if (!settled && !stoppingAttempt) void stopAttempt()
      }
      if (!streaming) pollingTimer = setTimeout(pollProgress, 800)
      const result = streaming
        ? await sendStreamingChat(request, deliverySignal, (event) => {
            if (!isCurrent() || stoppingAttempt || settled) return
            if (event.type === 'start') {
              register(event.result)
              userMessage.messageId = event.result.userMessageId
              userMessage.turnId = event.result.userMessageId
              reply.turnId = event.result.userMessageId
            } else if (event.type === 'progress') {
              if (event.progress.taskPlan && !updatePlan(event.progress.taskPlan)) return
              reply.progress = event.progress
            } else if (event.type === 'step') {
              if (event.step.stepId && reply.progress?.stepId === event.step.stepId) reply.progress = undefined
              reply.steps = [...(reply.steps ?? []), event.step]
            } else {
              const first = !reply.content
              reply.content += event.content
              if (!event.content) return
              if (!first) {
                frame ??= requestAnimationFrame(flushFrame)
                return
              }
            }
            publish()
          })
        : await sendChat(request, deliverySignal)
      cancelFrame()
      if (isCurrent()) applyResult(result, Boolean(previous))
      return true
    } catch (failure) {
      flushFrame()
      if (!isCurrent() || settled) return sent
      if (!sent) {
        if (!previous) writeTurn(origin, requestId, [])
        const fallback = image ? '图片上传失败，消息未发送。请检查网络后重试。' : '未能核对发送状态，请重试。'
        setError(destination, fallback, image ? 'upload' : undefined)
        return Boolean(previous)
      }
      delivery.abort()
      const issue = apiIssue(failure)
      if (!issue) setError(destination, '网络连接中断，正在恢复回答…')
      try {
        const saved = issue && issue.kind !== 'uncertain'
          ? await getChatResult(requestId, controller.signal)
          : await recoverResult(requestId, controller.signal)
        if (!isCurrent() || settled) return true
        setError(destination, '')
        if (saved) {
          applyResult(saved.status === 'failed' && request.imageId && issue?.kind === 'image'
            ? { ...saved, errorCode: 'image_missing', message: issue.text } : saved, true)
          return true
        }
        if (issue?.kind === 'uncertain') {
          if (isDraft(destination)) pendingDrafts.current.set(requestId, destination)
          showUnconfirmed('unknown', issue.text)
          return true
        }
        rememberRequest(requestId, false)
        if (!previous && issue) {
          writeTurn(origin, requestId, [])
          setError(destination, issue.text, issue.kind)
          return false
        }
        showUnconfirmed('unsaved', issue?.text)
      } catch {
        if (isCurrent() && !settled) {
          setError(destination, '')
          if (isDraft(destination)) pendingDrafts.current.set(requestId, destination)
          showUnconfirmed('unknown')
        }
      }
      return true
    } finally {
      cancelFrame()
      delivery.abort()
      clearTimeout(pollingTimer)
      if (isCurrent()) {
        inFlight.current = null
        setPendingId(null)
        setStopping(false)
        setCanStop(false)
      }
    }
  }

  const forgetErrors = useCallback((ids: Set<string>) => {
    setErrors((items) => Object.fromEntries(Object.entries(items).filter(([id]) => !ids.has(id))))
  }, [])

  return {
    pendingId, forgetErrors, canStop, stopping, stop: () => inFlight.current?.stop?.(),
    sendError: errors[activeId],
    clearError: (sessionId: string) => setError(sessionId, ''),
    send: (question: string, streaming: boolean, image?: File, scope?: DocumentScopeRequest) =>
      runSend(question, streaming, image, undefined, scope),
    retry: (message: ChatMessage, streaming: boolean) => runSend(message.content, streaming, undefined, message),
  }
}
