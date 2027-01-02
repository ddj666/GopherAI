import { canAdoptSubmission, keepDeliveryRevision } from './sendIdentity'
import { classifyPending } from './pendingRecovery'
import { inspectDraft } from './draftReceipt'
import { draftChannel } from './channel'
import { changeDelivery, claimDraftSend, updatePreparation, type SendClaim } from './sendClaim'
import { loadImage } from './attachments'
import { canSubmit, conflictCopy, storedDraft } from './conflict'
import { api, checkResult, type ApiResult } from '../../../shared/api/client'
import { scopeRecovery } from '../hooks/chatRecovery'
import { getToken } from '../../../shared/api/credentials'
import { canClearDraft, forgetOwner, hasContent, maintain, loadDrafts, loadPending, inspectRecovery, observePending, openDrafts, remember, saveDraft, settle,
  type Draft, type Pending, type Delivery } from './database'

interface Snapshot {
  drafts: Record<string, Draft>
  ready: boolean
  notice?: string
}

export function draftStore(selectCopy: (key: string, id: string) => void) {
  const token = getToken()
  let state: Snapshot = { drafts: {}, ready: false }
  const listeners = new Set<() => void>()
  let db: IDBDatabase | undefined
  let owner = ''
  let closed = false
  const holderId = crypto.randomUUID()
  let channel: ReturnType<typeof draftChannel>
  let memoryOnly = false
  const pending = new Map<string, Pending>()
  const submissionListeners = new Set<(id: string) => void>()
  function onSubmission(listener: (id: string) => void) {
    submissionListeners.add(listener)
    return () => { submissionListeners.delete(listener) }
  }
  function adopt(saved: Pending) {
    const current = pending.get(saved.requestId)
    if (current && !canAdoptSubmission(saved, current)) return
    pending.set(saved.requestId, { ...saved, sessionKey: saved.storageKey ?? saved.sessionKey })
    publish({})
    for (const listener of submissionListeners) listener(saved.requestId)
  }
  const versions = new Map<string, string>()
  const dirty = new Set<string>()
  let queue = Promise.resolve()
  let timer: number | undefined
  let deadline: number | undefined
  function publish(change: Partial<Snapshot>) {
    state = { ...state, ...change }
    for (const listener of listeners) listener()
  }
  const storageWarning = '无法保存本地草稿，本次编辑仅在当前页面保留。'
  function fallback() {
    if (valid()) publish({ notice: storageWarning })
  }
  function valid() {
    return !closed && getToken() === token
  }
  function enqueue(run: (db: IDBDatabase) => Promise<void>) {
    queue = queue.then(async () => {
      if (db && valid()) await run(db)
    }).catch(fallback)
    return queue
  }
  const missingWarning = '原稿已不在本机，无法确认是否发送。请先查看历史，编辑后可另存或清空。'
  // Never infer acceptance from absence alone. A late check must not touch
  // another revision, even when the same key is used again in a formal session.
  function reconcile(key: string, onConflict = false) {
    const revision = state.drafts[key]?.revision
    if (!revision || versions.get(key) !== revision || dirty.has(key)) return queue
    return enqueue(async database => {
      const result = await inspectDraft(database, owner, key, revision)
      if (!valid() || state.drafts[key]?.revision !== revision || dirty.has(key)) return
      if (result.receipt) {
        const { requestId, executionId } = result.receipt
        if (requestId && !result.pending && pending.get(requestId)?.executionId === executionId) pending.delete(requestId)
        const drafts = { ...state.drafts }
        delete drafts[key]
        versions.delete(key)
        publish({ drafts, notice: result.receipt.outcome === 'accepted' ? '这份草稿已发送。' : '其他页面已清空这份草稿。' })
      } else if (result.submission) {
        adopt(result.submission)
      } else if (!result.revision) {
        publish({ notice: missingWarning })
      } else if (onConflict && result.revision !== revision) {
        dirty.add(key)
      }
    })
  }
  async function handleConflict(key: string) {
    await reconcile(key, true)
    if (dirty.has(key)) await flush()
  }
  function flush() {
    clearTimeout(timer)
    clearTimeout(deadline)
    deadline = undefined
    for (const key of dirty) {
      void enqueue(async database => {
        const draft = state.drafts[key]
        if (!dirty.has(key) || !draft) return
        const saved = await saveDraft(database, owner, key, draft, versions.get(key))
        if (!valid()) return
        const latest = state.drafts[key]
        if (latest === draft || (latest?.revision === draft.revision && latest.scopeSnapshot === draft.scopeSnapshot)) dirty.delete(key)
        if (saved.recheck) { void reconcile(key); return }
        if (saved.clearedRevision) channel?.post({ type: 'cleared', key, revision: saved.clearedRevision })
        if (saved.conflict) {
          if (saved.id === key) {
            publish({ notice: '其他标签页已修改原稿，本次清空只影响当前页面。' })
            return
          }
          if (!latest) return
          const drafts = { ...state.drafts, [saved.id]: conflictCopy(key, latest) }
          delete drafts[key]
          versions.delete(key)
          if (saved.original) {
            drafts[key] = storedDraft(saved.original)
            versions.set(key, saved.original.revision)
          }
          versions.set(saved.id, draft.revision)
          // Move edits made while the transaction was committing to the new key.
          if (dirty.delete(key)) dirty.add(saved.id)
          publish({ drafts, notice: '其他标签页已修改原稿，本页已保存独立副本。' })
          selectCopy(key, saved.id)
          if (dirty.has(saved.id)) void flush()
          return
        }
        if (!dirty.size && state.notice === storageWarning) publish({ notice: undefined })
        if (hasContent(draft)) versions.set(key, draft.revision)
        else versions.delete(key)
      })
    }
    return queue
  }
  function update(key: string, patch: Partial<Draft>) {
    if (!valid()) return
    const current = state.drafts[key]
    const revision = keepDeliveryRevision(current, patch) ? current.revision : crypto.randomUUID()
    const draft = { ...current, ...patch, revision }
    draft.question ??= ''
    if ('image' in patch) {
      draft.attachmentId = patch.image ? crypto.randomUUID() : undefined
      draft.imageState = patch.image ? 'ready' : 'none'
      draft.imageSize = patch.image?.size
    }
    if ('documentScope' in patch) draft.scopeState = 'ready'
    publish({ drafts: { ...state.drafts, [key]: draft }, notice: state.notice === storageWarning ? storageWarning : undefined })
    dirty.add(key)
    clearTimeout(timer)
    if ('image' in patch || 'documentScope' in patch || 'scopeSnapshot' in patch) void flush()
    else {
      timer = window.setTimeout(flush, 300)
      deadline ??= window.setTimeout(flush, 2000)
    }
  }
  let imageRead = 0
  async function restoreImage(key: string, retry = false) {
    const ticket = ++imageRead
    const draft = state.drafts[key]
    if (!db || !valid() || !draft?.attachmentId || draft.image || (!retry && draft.imageState !== 'loading')) return
    const result = await loadImage(db, owner, key, draft.attachmentId)
    const current = state.drafts[key]
    if (ticket !== imageRead || !valid() || current?.attachmentId !== draft.attachmentId) return
    publish({ drafts: { ...state.drafts, [key]: { ...current, ...result } } })
  }
  async function init(signal: AbortSignal, restore: (key: string) => void) {
    try {
      const { data } = await api.get<ApiResult & { userId: string }>('/user/me', {
        signal: AbortSignal.any([signal, AbortSignal.timeout(4000)]),
      })
      checkResult(data, '账号暂不可用')
      if (!/^[1-9][0-9]*$/.test(data.userId)) throw new Error('账号编号无效')
      if (signal.aborted || !valid()) return
      owner = location.origin + ':' + data.userId
      scopeRecovery(owner)
      const opened = await openDrafts(() => {
        if (valid() && !signal.aborted) publish({ notice: '请刷新其他标签页以完成草稿升级。' })
      }, () => {
        if (!valid()) return
        db = undefined
        publish({ notice: '草稿库已升级，请保留当前输入并刷新页面。' })
      })
      if (signal.aborted || !valid()) { opened.close(); return }
      db = opened
      channel = draftChannel(owner, event => {
        if (!valid() || state.drafts[event.key]?.revision !== event.revision) return
        void reconcile(event.key)
      })
      let damaged = false
      const requests = await loadPending(db, owner).catch(() => { damaged = true; return [] })
      if (signal.aborted || !valid()) return
      for (const request of requests) {
        if (request.storageKey) request.sessionKey = request.storageKey
        pending.set(request.requestId, request)
      }
      const dataSet = await loadDrafts(opened, owner)
      if (signal.aborted || !valid()) return
      for (const [key, draft] of Object.entries(dataSet.drafts)) versions.set(key, draft.revision)
      publish({ drafts: dataSet.drafts, ready: true, notice: damaged ? '部分待确认消息暂时无法读取。' : undefined })
      const recent = Object.keys(dataSet.drafts)[0]
      if (recent) restore(recent)
      void enqueue(database => maintain(database, owner))
    } catch {
      if (!signal.aborted && valid()) {
        memoryOnly = !db
        fallback()
        publish({ ready: true })
      }
    }
  }
  async function recoveryState(item: Pending) {
    const key = item.storageKey ?? item.sessionKey
    const revision = state.drafts[key]?.revision
    const local = classifyPending(item, revision)
    if (!db) return { kind: local, recovery: item.recovery }
    const snapshot = await inspectRecovery(db, owner, item)
    if (pending.get(item.requestId) !== item || !valid()) return
    if (snapshot.kind === 'changed') {
      if (snapshot.saved.executionId !== item.executionId) pending.delete(item.requestId)
      adopt(snapshot.saved)
      return
    }
    if (snapshot.kind === 'released') {
      pending.delete(item.requestId)
      publish({})
      return { kind: 'released' as const, recovery: undefined }
    }
    return { ...snapshot, kind: snapshot.kind === 'recoverable' ? local : snapshot.kind }
  }

  async function observe(item: Pending, missing: boolean, now: number) {
    if (!db || !valid() || pending.get(item.requestId) !== item) return
    const recovery = await observePending(db, owner, item, missing, now)
    if (!valid() || pending.get(item.requestId) !== item) return
    if (recovery) {
      pending.set(item.requestId, { ...item, recovery, phase: 'uncertain' })
      publish({})
    }
    return recovery
  }

  async function transition(item: Pending, phase: NonNullable<Pending['phase']>,
    confirmed?: Pick<Pending, 'expectedScopeVersion' | 'expectedSelectedDocumentIds'>) {
    if (!valid() || pending.get(item.requestId) !== item) return false
    const next = { ...item, ...confirmed, phase }
    const resubmit = phase === 'submitted'
    if (resubmit) {
      await flush()
      if (item.phase !== 'resendable' || !eligible(item.sessionKey, item.draftRevision)) return false
      next.submittedAt = Math.max(Date.now(), (item.submittedAt ?? 0) + 1)
    }
    let changed = memoryOnly
    await enqueue(async database => {
      const result = await changeDelivery(database, owner, item, next)
      changed = result.kind === 'updated'
      if (!valid() || pending.get(item.requestId) !== item) return
      if (result.kind === 'stale') adopt(result.pending)
      if (result.kind === 'released') {
        pending.delete(item.requestId)
        publish({})
      }
    })
    if (!valid() || pending.get(item.requestId) !== item || !changed) return false
    pending.set(item.requestId, next)
    if (resubmit && item.draftRevision) channel?.post({ type: 'submitted', key: item.sessionKey,
      revision: item.draftRevision, requestId: item.requestId })
    publish({})
    return !resubmit || eligible(item.sessionKey, item.draftRevision)
  }
  function finish(id: string, outcome: Delivery, terminal = true, execution?: string) {
    const item = pending.get(id)
    if (!item || !valid() || outcome === 'unknown' || (execution && execution !== item.executionId)) return
    const accepted = outcome === 'accepted'
    const key = item.storageKey ?? item.sessionKey
    function committed() {
      if (!valid()) return
      if (terminal && pending.get(id) === item) pending.delete(id)
      let drafts = state.drafts
      if (accepted && item?.draftRevision) {
        if (versions.get(key) === item.draftRevision) versions.delete(key)
        if (canClearDraft(item, state.drafts[key]?.revision)) {
          drafts = { ...state.drafts }
          delete drafts[key]
          dirty.delete(key)
        }
        if (!memoryOnly) channel?.post({ type: 'accepted', key, revision: item.draftRevision, requestId: id })
      }
      if (terminal || drafts !== state.drafts) publish({ drafts })
    }
    if (memoryOnly) committed()
    else void enqueue(async database => {
      if (await settle(database, owner, item, accepted, terminal)) committed()
    })
  }
  function eligible(key: string, revision?: string) {
    const draft = state.drafts[key]
    return valid() && (!revision || (draft?.revision === revision && canSubmit(draft)))
  }
  async function prepareSend(item: Pending): Promise<{
    ok: boolean; claim?: SendClaim; follow?: string; message?: string
  }> {
    const { sessionKey: key, draftRevision: revision } = item
    if (!revision) return { ok: valid() }
    await flush()
    if (!eligible(key, revision)) return { ok: false }
    if (memoryOnly) return { ok: true }
    const unavailable = { ok: false, message: '无法确认草稿发送状态，请稍后重试。' }
    if (!db || versions.get(key) !== revision) return unavailable
    try {
      const result = await claimDraftSend(db, owner, item, holderId)
      if (result.kind === 'acquired') return { ok: true, claim: result.claim }
      if (result.kind === 'conflict') {
        if (eligible(key, revision)) await handleConflict(key)
        return { ok: false }
      }
      if (result.kind === 'submitted') {
        const { requestId, executionId } = result.claim
        pending.set(requestId, result.pending ?? { requestId, executionId, sessionKey: key,
          draftRevision: revision, submittedAt: result.claim.submittedAt })
        publish({})
        return { ok: false, follow: requestId }
      }
      return { ok: false, message: '其他页面正在发送这份草稿，请稍后查看。' }
    } catch { return unavailable }
  }
  function preparation(key: string, claim: SendClaim, action: 'release' | 'renew') {
    if (valid() && db) void updatePreparation(db, owner, key, claim, action).catch(fallback)
  }
  async function start(item: Pending, claim?: SendClaim) {
    const { sessionKey: key, draftRevision: revision } = item
    await flush()
    if (!eligible(key, revision)) return false
    if (!memoryOnly && revision && (!db || !claim)) return false
    item.submittedAt = Date.now()
    item.phase = 'submitted'
    let same = memoryOnly || (!revision && item.expectedExecutionId === undefined)
    await enqueue(async database => {
      if (eligible(key, revision)) {
        same = await remember(database, owner, item, versions.get(key), claim)
      }
    })
    if (!same) {
      if (item.expectedExecutionId !== undefined && db) {
        const prior = pending.get(item.requestId)
        const snapshot = await inspectRecovery(db, owner, item)
        if (valid() && pending.get(item.requestId) === prior && snapshot.kind === 'changed' && snapshot.saved.sessionKey === key) {
          pending.delete(item.requestId)
          adopt(snapshot.saved)
        }
      } else if (eligible(key, revision) && db) await handleConflict(key)
      return false
    }
    if (!eligible(key, revision)) {
      await enqueue(async database => { await settle(database, owner, item, false, true) })
      return false
    }
    pending.set(item.requestId, item)
    if (revision) channel?.post({ type: 'submitted', key, revision, requestId: item.requestId })
    return true
  }
  function logout() {
    closed = true
    channel?.close()
    channel = undefined
    clearTimeout(timer)
    clearTimeout(deadline)
    pending.clear()
    dirty.clear()
    publish({ drafts: {}, ready: false })
    if (db) void forgetOwner(db, owner).catch(fallback)
  }
  function dispose() {
    channel?.close()
    channel = undefined
    imageRead++
    const connection = db
    void flush().then(() => connection?.close())
  }
  return { get owner() { return owner }, init, recoveryState, observe, onSubmission, reconcile, restoreImage, prepareSend, pending, flush, transition, preparation, start, finish, update, logout, dispose, valid,
    snapshot: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
  }
}
export type DraftStore = ReturnType<typeof draftStore>
