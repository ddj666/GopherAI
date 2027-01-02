import { progressUpdate, streamUpdate } from '../utils/activeSteps'
import { confirmedLegacyScope, deliveryIdentity, sameDeliveryScope } from '../drafts/sendIdentity'
import { renewInterval, type SendClaim } from '../drafts/sendClaim'
import { isFinal } from '../utils/recoveryResult'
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
import { initialMessages, finalTurnMessages, turnMessages, unconfirmedMessages, type ChatMessage } from '../utils/chatMessages'
import { isDraft } from '../../sessions/useChatSessions'

type Expected = Pick<ChatRequest, 'expectedScopeVersion' | 'expectedSelectedDocumentIds'>

interface SendNotice {
  text: string
  kind?: 'execution' | 'upload' | 'documents' | 'image' | 'busy' | 'uncertain' | 'scope'
}

interface SendCallbacks {
  storage: DraftStore
  ready: boolean
  activeId: string
  isSyncing: (sessionId: string) => boolean
  bindSession: (origin: string, result: ChatResult) => void
  writeTurn: (sessionId: string, requestId: string, messages: ChatMessage[]) => void
  registerSession: (result: ChatResult, draftId?: string, open?: boolean) => void
}

function canRetry(saved: ChatResult, previous: ChatMessage) {
  return (saved.executionId ?? '') === (previous.executionId ?? '') && saved.status === previous.status &&
    (saved.status === 'failed' || saved.status === 'stopped')
}

// A retry must use the original question and image, never the current selection.
function retryInput(saved: ChatResult, previous: ChatMessage) {
  const { sessionId, question, imageId, imageWidth, imageHeight } = saved
  return {
    request: { sessionId, question, imageId, retry: true, expectedExecutionId: previous.executionId ?? '',
      expectedScopeVersion: undefined, expectedSelectedDocumentIds: undefined, documentScope: undefined },
    message: { content: question, imageId, imageWidth, imageHeight, documentScope: undefined },
  }
}

export function useChatSend({ storage, ready, activeId, isSyncing, bindSession, writeTurn, registerSession }: SendCallbacks) {
  const { index, tasks, active, refresh, markRead, notify, unread, stop, canStop, stopping } = useChatTasks(activeId)
  const [errors, setErrors] = useState<Record<string, SendNotice | undefined>>({})
  const { invalidate, checkLater, manualCheck, paused, commitFinal, transferToRecovery } = useChatRecovery({
    storage, ready, notify, index, active, refresh, bindSession, registerSession, writeTurn,
  })

  function setError(sessionId: string, text: string, kind?: SendNotice['kind']) {
    setErrors((items) => ({ ...items, [sessionId]: text ? { text, kind } : undefined }))
  }

  async function runSend(
    question: string, streaming: boolean, image?: File, previous?: ChatMessage, scope?: DocumentScopeRequest, draftRevision?: string, expected?: Expected,
  ) {
    const origin = activeId
    const pending = draftRevision ? [...storage.pending.values()].find(item =>
      item.sessionKey === origin && item.draftRevision === draftRevision) : undefined
    const replay = pending?.phase === 'resendable' ? pending : undefined
    if (!previous && pending && !replay) {
      setError(origin, '正在核对上一条消息，请稍后再试。', 'uncertain')
      checkLater(pending.requestId)
      return false
    }
    if (!ready || !storage.valid() || !question.trim() || index.sessions.has(origin) || isSyncing(origin)) return false

    const { requestId, executionId } = deliveryIdentity(replay, previous?.requestId)
    const pendingRetry = previous && previous.status !== 'unsaved' ? storage.pending.get(requestId) : undefined
    const retryId = previous && pendingRetry?.expectedExecutionId === (previous.executionId ?? '') &&
      pendingRetry.sessionKey === origin && !pendingRetry.accepted ? pendingRetry.executionId : executionId
    const controller = new AbortController()
    const attempt: Task = { requestId, controller, origin, destination: origin,
      label: question.trim().slice(0, 100), executionId: retryId, stopping: false }
    if (!index.start(attempt)) return false
    markRead(origin)
    refresh()
    invalidate(requestId)
    const isCurrent = () => index.owns(attempt) && storage.valid()

    let stoppingAttempt = false
    let settled = false
    const receiving = () => isCurrent() && !stoppingAttempt && !settled
    let transferred = false
    let stopPolling: (() => void) | undefined
    // 停止接口可能先确认终态。届时只结束本轮传输和轮询，仍由 finally 释放发送锁。
    const delivery = new AbortController()
    const deliverySignal = AbortSignal.any([controller.signal, delivery.signal])
    const draft = isDraft(origin)
    const request: ChatRequest = {
      ...expected,
      modelType: 'auto',
      requestId,
      executionId: attempt.executionId,
      question: question.trim(),
      sessionId: draft ? undefined : origin,
      imageId: replay?.imageId ?? previous?.imageId,
      documentScope: draft ? previous?.documentScope ?? scope : undefined,
    }

    const { userMessage, reply } = initialMessages(request, previous)

    function bindTurn(id: number) {
      userMessage.messageId = id
      userMessage.turnId = id
      reply.turnId = id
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

    function applyProgress(update: Partial<ChatMessage> | null) {
      if (!update) return
      Object.assign(reply, update)
      publish()
    }

    function register(result: ChatResult) {
      if (!isDraft(attempt.destination) && result.sessionId !== attempt.destination) throw new Error('收到的会话编号有误')
      if (attempt.destination !== result.sessionId) {
        if (!index.bind(attempt, result.sessionId)) throw new Error('会话已绑定其他请求')
        refresh()
      }
      bindSession(origin, result)
      if (result.status === 'processing') storage.finish(requestId, 'accepted', false, result.executionId)
      bindTurn(result.userMessageId)
    }

    function showUnconfirmed(status: 'unknown' | 'unsaved', error?: string) {
      writeTurn(origin, requestId, unconfirmedMessages({ ...userMessage, status, error }, reply))
    }

    function applyResult(result: ChatResult, recovered: boolean) {
      if (settled || transferred) return
      const unexpected = (sent && result.executionId && result.executionId !== request.executionId)
        || (!isDraft(attempt.destination) && result.sessionId !== attempt.destination)
      if (unexpected || !result.executionId || (result.status !== 'processing' && !isFinal(result))) {
        delivery.abort()
        showUnconfirmed('unknown')
        rememberRequest(requestId, true)
        return
      }
      register(result)
      if (result.status === 'processing') {
        delivery.abort()
        // A read before retry may find another tab's execution.
        if (!sent) attempt.executionId = result.executionId
        transferred = transferToRecovery(result, attempt, reply.content ? reply : undefined)
        if (!transferred && isCurrent()) showUnconfirmed('unknown')
        rememberRequest(requestId, true)
        return
      }
      settled = true
      setError(attempt.destination, '')
      attempt.stop = undefined
      refresh()
      delivery.abort()
      const messages = finalTurnMessages(result, reply, recovered)
      if (messages[1] && reply.sentAt && result.executionId === request.executionId && active.current === attempt.destination)
        messages[1].sentAt = reply.sentAt
      commitFinal(attempt, origin, result, messages)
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
        setError(attempt.destination, '停止结果待确认，请检查发送结果。')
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
    let claim: SendClaim | undefined
    let renewal: number | undefined
    try {
      if (previous) {
        const saved = await getChatResult(requestId, controller.signal)
        if (!isCurrent()) return false
        if (saved) {
          if (!canRetry(saved, previous)) {
            applyResult(saved, true)
            return true
          }
          originalTurn = turnMessages(saved, true)
          register(saved)
          const retry = retryInput(saved, previous)
          Object.assign(request, retry.request)
          Object.assign(userMessage, retry.message)
        } else if (previous.status !== 'unsaved') {
          writeTurn(origin, requestId, [{ ...userMessage, status: 'unsaved', error: '服务器还没有保存这条消息。' }])
          rememberRequest(requestId, false)
          storage.finish(requestId, 'unsaved')
          return true
        }
      }

      if (replay) {
        // Query before an explicit redelivery. A previous POST may still be in transit.
        const saved = await getChatResult(requestId, AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]))
        if (!isCurrent()) return false
        if (saved) {
          if (saved.question !== request.question || saved.imageId !== request.imageId ||
            saved.executionId !== replay.executionId) {
            setError(origin, '原请求状态已变化，请检查原记录。', 'uncertain')
            return false
          }
          applyResult(saved, true)
          return true
        }
        const legacy = confirmedLegacyScope(replay, storage.snapshot().drafts[origin])
        if (!sameDeliveryScope(replay, expected) && !(legacy && expected?.expectedScopeVersion)) {
          setError(origin, '原请求的资料范围已变化，请重新核对。', 'scope')
          return false
        }
        if (Boolean(image) !== Boolean(replay.imageId)) {
          setError(origin, '图片与原请求不一致，请检查原记录。', 'image')
          return false
        }
        if (!await storage.transition(replay, 'submitted', legacy ? expected : undefined)) {
          if (isCurrent()) {
            setError(origin, '发送状态已变化，正在检查原请求。', 'uncertain')
            checkLater(requestId)
          }
          return false
        }
        publish()
      } else {
        const item = { requestId, executionId: request.executionId, sessionKey: origin, draftRevision,
          expectedExecutionId: request.expectedExecutionId, ...expected }
        const prepared = await storage.prepareSend(item)
        claim = prepared.claim
        if (!isCurrent()) return false
        if (!prepared.ok) {
          if (prepared.follow) {
            setError(origin, '其他页面已提交，正在核对原请求。', 'uncertain')
            checkLater(prepared.follow)
          }
          if (prepared.message) setError(origin, prepared.message)
          return false
        }
        if (image && claim) {
          const current = claim
          renewal = window.setInterval(() => storage.preparation(origin, current, 'renew'), renewInterval)
        }
        publish()
        if (image) {
          const uploaded = await uploadChatImage(image, controller.signal)
          if (!isCurrent()) return false
          request.imageId = uploaded.imageId
          Object.assign(userMessage, uploaded)
          publish()
        }

        clearInterval(renewal)
        if (!await storage.start({ ...item, imageId: request.imageId }, claim)) {
          if (!isCurrent()) return false
          if (request.retry) {
            writeTurn(origin, requestId, originalTurn)
            setError(origin, '其他页面已提交，请核对发送结果。', 'uncertain')
            checkLater(requestId)
          } else {
            setError(origin, '草稿或发送状态已变化，请核对后重试。')
            if (!previous) writeTurn(origin, requestId, [])
          }
          return false
        }
      }
      if (!isCurrent()) return false
      rememberRequest(requestId, true)
      sent = true
      attempt.stop = () => {
        if (receiving()) void stopAttempt()
      }
      refresh()
      if (!streaming) stopPolling = watchProgress(requestId, request.executionId, deliverySignal,
        () => active.current === attempt.destination, (value, changed) => {
          if (!receiving()) return
          if (isDraft(attempt.destination)) {
            register({ ...value, question: request.question })
          } else if (attempt.destination !== value.sessionId) return
          else if (!userMessage.messageId) {
            storage.finish(requestId, 'accepted', false, request.executionId)
            bindTurn(value.userMessageId)
          }
          if (value.stopping && !attempt.stopping) {
            attempt.stopping = true
            refresh()
          }
          if (changed) applyProgress(progressUpdate(reply, value))
        })
      if (document.visibilityState === 'visible') reply.sentAt = performance.now()
      const result = streaming
        ? await sendStreamingChat(request, deliverySignal, (event) => {
            if (!receiving()) return
            if (event.type === 'start') {
              register(event.result)
              return publish()
            }
            if (event.type !== 'delta') return applyProgress(streamUpdate(reply, event))
            if (!event.content) return
            const first = !reply.content
            reply.content += event.content
            if (first) return publish()
            frame ??= requestAnimationFrame(flushFrame)
          })
        : await sendChat(request, deliverySignal)
      cancelFrame()
      if (isCurrent()) applyResult(result, Boolean(previous))
      return true
    } catch (failure) {
      flushFrame()
      if (!isCurrent() || settled || transferred) return sent
      if (!sent) {
        if (!previous) writeTurn(origin, requestId, [])
        if (replay) {
          setError(origin, '未能核对原请求，请稍后重试。', 'uncertain')
          return false
        }
        const fallback = image ? '图片上传失败，消息未发送。请检查网络后重试。' : '未能核对发送状态，请重试。'
        setError(attempt.destination, fallback, image ? 'upload' : undefined)
        return Boolean(previous)
      }
      delivery.abort()
      const issue = apiIssue(failure)
      if (request.retry && issue?.kind === 'execution') {
        // This POST was refused. A fresh GET belongs to the winning execution, not to this attempt.
        storage.finish(requestId, 'rejected', true, request.executionId)
        attempt.stop = undefined
        try {
          const latest = await getChatResult(requestId, controller.signal)
          if (!isCurrent()) return true
          if (latest && latest.sessionId === origin && latest.executionId !== request.expectedExecutionId) {
            sent = false
            applyResult(latest, true)
            return true
          }
        } catch { /* Keep the original reply if the winner could not be read. */ }
        if (isCurrent()) {
          writeTurn(origin, requestId, originalTurn)
          setError(origin, issue.text, 'uncertain')
          checkLater(requestId)
        }
        return true
      }
      if (issue?.kind === 'conflict' || (replay && issue)) {
        showUnconfirmed('unknown', issue.text)
        setError(attempt.destination, issue.text, issue.kind === 'conflict' ? 'uncertain' : issue.kind)
        if (issue.kind !== 'conflict') checkLater(requestId)
        return true
      }
      const invalidSelection = issue?.kind === 'documents' && draft && request.documentScope?.mode === 'selected'
      if (issue?.kind === 'busy' || issue?.kind === 'scope' || invalidSelection) {
        storage.finish(requestId, 'rejected')
        rememberRequest(requestId, false)
        // A rejected retry keeps the saved answer in its original position.
        writeTurn(origin, requestId, originalTurn)
        setError(attempt.destination, issue.text, issue.kind)
        return false
      }
      if (!issue) setError(attempt.destination, '网络连接中断，正在恢复回答…')
      try {
        const saved = issue && issue.kind !== 'uncertain'
          ? await getChatResult(requestId, controller.signal)
          : await recoverResult(requestId, controller.signal)
        if (!isCurrent() || settled) return true
        setError(attempt.destination, '')
        if (saved) {
          applyResult(saved.status === 'failed' && request.imageId && issue?.kind === 'image'
            ? { ...saved, errorCode: 'image_missing', message: issue.text } : saved, true)
          return true
        }
        const pendingSend = storage.pending.get(requestId)
        if (!issue && pendingSend?.draftRevision) {
          await storage.transition(pendingSend, 'uncertain')
          if (!isCurrent() || settled) return true
          showUnconfirmed('unknown')
          checkLater(requestId)
          return true
        }
        if (issue?.kind === 'uncertain') {
          showUnconfirmed('unknown', issue.text)
          return true
        }
        rememberRequest(requestId, false)
        storage.finish(requestId, issue ? 'rejected' : 'unsaved', true, request.executionId)
        if (!previous && issue) {
          writeTurn(origin, requestId, [])
          setError(attempt.destination, issue.text, issue.kind)
          return false
        }
        showUnconfirmed('unsaved', issue?.text)
      } catch {
        if (isCurrent() && !settled) {
          setError(attempt.destination, '')

          showUnconfirmed('unknown')
        }
      }
      return true
    } finally {
      clearInterval(renewal)
      if (!sent && claim) storage.preparation(origin, claim, 'release')
      cancelFrame()
      delivery.abort()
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
    checkResult: manualCheck, paused, tasks, markRead, unread, forgetErrors, canStop, stopping, stop,
    sendError: errors[activeId],
    clearError: (sessionId: string) => setError(sessionId, ''),
    send: (question: string, streaming: boolean, image?: File, scope?: DocumentScopeRequest, draftRevision?: string, expected?: Expected) =>
      runSend(question, streaming, image, undefined, scope, draftRevision, expected),
    retry: (message: ChatMessage, streaming: boolean, expected?: Expected) =>
      runSend(message.content, streaming, undefined, message, undefined, undefined,
        message.status === 'unsaved' ? expected : undefined),
  }
}
