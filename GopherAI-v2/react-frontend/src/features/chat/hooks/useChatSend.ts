import { isFinal, resultLabels } from '../utils/recoveryResult'
import { useChatRecovery } from './useChatRecovery'
import type { DraftStore } from '../drafts/store'
import { watchProgress } from './chatProgress'
import { rememberRequest, waitForNetwork, recoverResult } from './chatRecovery'
export { clearPendingChatRequests } from './chatRecovery'
import type { Task } from '../utils/chatTasks'
import { useChatTasks } from './useChatTasks'
import { useCallback, useState } from 'react'
import {
  getChatResult, sendChat, sendStreamingChat, stopChat, type ChatRequest, type ChatResult,
} from '../api/chat'
import { uploadChatImage } from '../../images/api/images'
import { confirmStop } from '../utils/confirmStop'
import { apiIssue } from '../../../shared/api/client'
import type { DocumentScopeRequest } from '../../documents/api/documents'
import { validTasks, turnMessages, type ChatMessage } from '../utils/chatMessages'
import { isDraft } from '../../sessions/useChatSessions'

interface SendNotice {
  text: string
  kind?: 'upload' | 'documents' | 'image' | 'busy' | 'uncertain'
}

interface SendCallbacks {
  storage: DraftStore
  ready: boolean
  activeId: string
  isSyncing: (sessionId: string) => boolean
  bindSession: (origin: string, result: ChatResult) => void
  writeTurn: (sessionId: string, requestId: string, messages: ChatMessage[]) => void
  restoreTurn: (result: ChatResult, openSession: boolean) => void
}

export function useChatSend({ storage, ready, activeId, isSyncing, bindSession, writeTurn, restoreTurn }: SendCallbacks) {
  const { index, tasks, active, refresh, markRead, notify, unread, stop, canStop, stopping } = useChatTasks(activeId)
  const [errors, setErrors] = useState<Record<string, SendNotice | undefined>>({})
  const { invalidate, checkLater, transferToRecovery } = useChatRecovery({
    storage, ready, notify, index, active, refresh, bindSession, restoreTurn, writeTurn,
  })

  function setError(sessionId: string, text: string, kind?: SendNotice['kind']) {
    setErrors((items) => ({ ...items, [sessionId]: text ? { text, kind } : undefined }))
  }

  async function runSend(
    question: string, streaming: boolean, image?: File, previous?: ChatMessage, scope?: DocumentScopeRequest, draftRevision?: string,
  ) {
    const origin = activeId
    const pending = draftRevision && [...storage.pending.values()].find(item =>
      item.sessionKey === origin && item.draftRevision === draftRevision)
    if (!previous && pending) {
      setError(origin, '正在核对上一条消息，请稍后再试。', 'uncertain')
      checkLater(pending.requestId)
      return false
    }
    if (!ready || !storage.valid() || !question.trim() || index.sessions.has(origin) || isSyncing(origin)) return false

    const requestId = previous?.requestId ?? crypto.randomUUID()
    const controller = new AbortController()
    const attempt: Task = { requestId, controller, marker: Symbol(), origin, destination: origin,
      label: question.trim().slice(0, 100), executionId: crypto.randomUUID(), stopping: false }
    if (!index.start(attempt)) return false
    markRead(origin)
    refresh()
    invalidate(requestId)
    const isCurrent = () => index.owns(attempt) && storage.valid()

    let destination = origin
    let stoppingAttempt = false
    let settled = false
    let transferred = false
    let stopPolling: (() => void) | undefined
    // 停止接口可能先确认终态。届时只结束本轮传输和轮询，仍由 finally 释放发送锁。
    const delivery = new AbortController()
    const deliverySignal = AbortSignal.any([controller.signal, delivery.signal])
    const request: ChatRequest = {
      modelType: 'auto',
      requestId,
      executionId: attempt.executionId,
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
      if (!isDraft(destination) && result.sessionId !== destination) throw new Error('收到的会话编号有误')
      if (destination !== result.sessionId) {
        destination = result.sessionId
        if (!index.bind(attempt, destination)) throw new Error('会话已绑定其他请求')
        refresh()
      }
      bindSession(origin, result)
      if (result.status === 'processing') storage.finish(requestId, 'accepted', false, result.executionId)
    }

    function showUnconfirmed(status: 'unknown' | 'unsaved', error?: string) {
      storage.finish(requestId, status, true, request.executionId)
      const messages: ChatMessage[] = [{ ...userMessage, status, error }]
      if (reply.content) messages.push({ ...reply, pending: false, status })
      writeTurn(origin, requestId, messages)
    }

    function applyResult(result: ChatResult, recovered: boolean) {
      if (settled) return
      const unexpected = (sent && result.executionId && result.executionId !== request.executionId)
        || (!isDraft(destination) && result.sessionId !== destination)
      if (unexpected || (result.status !== 'processing' && !isFinal(result))) {
        delivery.abort()
        showUnconfirmed('unknown')
        rememberRequest(requestId, true)
        return
      }
      register(result)
      settled = result.status !== 'processing'
      if (settled) {
        setError(destination, '')
        attempt.stop = undefined
        refresh()
      }
      delivery.abort()
      const messages = turnMessages(result, recovered)
      if (!result.replyId && reply.content && result.status !== 'completed') {
        messages.push({ ...reply, taskPlan: messages[0]?.taskPlan, pending: false, status: result.status })
      }
      writeTurn(origin, requestId, messages)
      if (!settled) {
        // A read before retry may discover an execution already running in another tab.
        if (!sent && result.executionId) attempt.executionId = result.executionId
        transferred = transferToRecovery(result, attempt, reply.content ? reply : undefined)
        if (!transferred) showUnconfirmed('unknown')
      } else {
        storage.finish(requestId, 'accepted', true, result.executionId)
        notify(origin, destination, resultLabels[result.status])
      }
      rememberRequest(requestId, result.status === 'processing')
    }

    async function stopAttempt() {
      flushFrame()
      stopPolling?.()
      stoppingAttempt = true
      attempt.stopping = true
      refresh()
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

        delivery.abort()
        showUnconfirmed('unknown', '停止结果待确认，请检查发送结果。')
        rememberRequest(requestId, true)
        setError(destination, '停止结果待确认，请检查发送结果。')
      } finally {
        if (isCurrent()) {
          stoppingAttempt = false
          attempt.stopping = false
          refresh()
        }
      }
    }

    setError(origin, '')
    let originalTurn = previous ? [previous] : []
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
          originalTurn = turnMessages(saved, true)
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
          storage.finish(requestId, 'unsaved')
          return true
        }
      }

      if (!await storage.prepareSend(origin, draftRevision) || !isCurrent()) return false
      publish()
      if (image) {
        const uploaded = await uploadChatImage(image, controller.signal)
        if (!isCurrent()) return false
        request.imageId = uploaded.imageId
        Object.assign(userMessage, uploaded)
        publish()
      }

      if (!await storage.start({ requestId, executionId: request.executionId, sessionKey: origin, draftRevision })) {
        if (isCurrent() && !previous) writeTurn(origin, requestId, [])
        return false
      }
      if (!isCurrent()) return false
      rememberRequest(requestId, true)
      sent = true
      attempt.stop = () => {
        if (!settled && !stoppingAttempt) void stopAttempt()
      }
      refresh()
      if (!streaming) stopPolling = watchProgress(requestId, request.executionId, deliverySignal,
        () => active.current === destination, (value, changed) => {
          if (!isCurrent() || stoppingAttempt || settled) return
          if (isDraft(destination)) {
            register({ ...value, question: request.question })
            userMessage.messageId = userMessage.turnId = reply.turnId = value.userMessageId
          } else if (destination !== value.sessionId) return
          else if (!userMessage.messageId) {
            storage.finish(requestId, 'accepted', false, request.executionId)
            userMessage.messageId = userMessage.turnId = reply.turnId = value.userMessageId
          }
          if (value.stopping && !attempt.stopping) {
            attempt.stopping = true
            refresh()
          }
          if (changed) {
            updatePlan(value.taskPlan)
            reply.progress = value.progress
            reply.steps = value.steps
            publish()
          }
        })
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
      if (issue?.kind === 'busy') {
        storage.finish(requestId, 'rejected')
        rememberRequest(requestId, false)
        if (previous) {
          // A rejected retry must keep the saved answer and its original position.
          writeTurn(origin, requestId, originalTurn)
        } else writeTurn(origin, requestId, [])
        setError(destination, issue.text, issue.kind)
        return false
      }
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

          showUnconfirmed('unknown', issue.text)
          return true
        }
        rememberRequest(requestId, false)
        storage.finish(requestId, issue ? 'rejected' : 'unsaved')
        if (!previous && issue) {
          writeTurn(origin, requestId, [])
          setError(destination, issue.text, issue.kind)
          return false
        }
        showUnconfirmed('unsaved', issue?.text)
      } catch {
        if (isCurrent() && !settled) {
          setError(destination, '')

          showUnconfirmed('unknown')
        }
      }
      return true
    } finally {
      cancelFrame()
      delivery.abort()
      stopPolling?.()
      if (!transferred && isCurrent()) {
        index.release(attempt)
        refresh()
      }
    }
  }

  const forgetErrors = useCallback((ids: Set<string>) => {
    setErrors((items) => Object.fromEntries(Object.entries(items).filter(([id]) => !ids.has(id))))
  }, [])

  return {
    checkResult: checkLater, tasks, markRead, unread, forgetErrors, canStop, stopping, stop,
    sendError: errors[activeId],
    clearError: (sessionId: string) => setError(sessionId, ''),
    send: (question: string, streaming: boolean, image?: File, scope?: DocumentScopeRequest, draftRevision?: string) =>
      runSend(question, streaming, image, undefined, scope, draftRevision),
    retry: (message: ChatMessage, streaming: boolean) => runSend(message.content, streaming, undefined, message),
  }
}
