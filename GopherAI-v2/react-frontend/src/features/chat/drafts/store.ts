import { loadImage } from './attachments'
import { canSubmit, conflictCopy, storedDraft } from './conflict'
import { api, checkResult, type ApiResult } from '../../../shared/api/client'
import { scopeRecovery } from '../hooks/chatRecovery'
import { getToken } from '../../../shared/api/credentials'
import { canClearDraft, forgetOwner, hasContent, matchesRevision, maintain, loadDrafts, loadPending, openDrafts, remember, saveDraft, settle,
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
  const pending = new Map<string, Pending>()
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
        if (latest?.revision === draft.revision) dirty.delete(key)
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
    const draft = { ...state.drafts[key], ...patch, revision: crypto.randomUUID() }
    draft.question ??= ''
    if ('image' in patch) {
      draft.attachmentId = patch.image ? crypto.randomUUID() : undefined
      draft.imageState = patch.image ? 'ready' : 'none'
      draft.imageSize = patch.image?.size
    }
    if ('documentScope' in patch) draft.scopeState = 'ready'
    publish({ drafts: { ...state.drafts, [key]: draft } })
    dirty.add(key)
    clearTimeout(timer)
    if ('image' in patch || 'documentScope' in patch) void flush()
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
        fallback()
        publish({ ready: true })
      }
    }
  }
  function finish(id: string, outcome: Delivery, terminal = true, execution?: string) {
    const item = pending.get(id)
    if (!item || !valid() || outcome === 'unknown' || (execution && execution !== item.executionId)) return
    const accepted = outcome === 'accepted'
    if (terminal) pending.delete(id)
    const key = item.sessionKey
    if (accepted && canClearDraft(item, state.drafts[key]?.revision)) {
      const drafts = { ...state.drafts }
      delete drafts[key]
      dirty.delete(key)
      publish({ drafts })
    }
    void enqueue(async database => {
      await settle(database, owner, item, accepted, terminal)
      const target = item.storageKey ?? key
      if (accepted && versions.get(target) === item.draftRevision) versions.delete(target)
    })
  }
  function eligible(key: string, revision?: string) {
    const draft = state.drafts[key]
    return valid() && (!revision || (draft?.revision === revision && canSubmit(draft)))
  }
  async function prepareSend(key: string, revision?: string) {
    if (!revision) return valid()
    await flush()
    if (!eligible(key, revision)) return false
    let same = true
    await enqueue(async database => {
      same = await matchesRevision(database, owner, key, versions.get(key))
    })
    if (!same && eligible(key, revision)) { dirty.add(key); await flush() }
    return same && eligible(key, revision)
  }
  async function start(item: Pending) {
    const { sessionKey: key, draftRevision: revision } = item
    await flush()
    if (!eligible(key, revision)) return false
    let same = true
    await enqueue(async database => {
      if (eligible(key, revision)) same = await remember(database, owner, item, versions.get(key))
    })
    if (!same) {
      if (eligible(key, revision)) { dirty.add(key); await flush() }
      return false
    }
    if (!eligible(key, revision)) {
      await enqueue(database => settle(database, owner, item, false, true))
      return false
    }
    pending.set(item.requestId, item)
    return true
  }
  function logout() {
    closed = true
    clearTimeout(timer)
    clearTimeout(deadline)
    pending.clear()
    dirty.clear()
    publish({ drafts: {}, ready: false })
    if (db) void forgetOwner(db, owner).catch(fallback)
  }
  function dispose() {
    imageRead++
    const connection = db
    void flush().then(() => connection?.close())
  }
  return { init, restoreImage, prepareSend, pending, flush, start, finish, update, logout, dispose, valid,
    snapshot: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
  }
}
export type DraftStore = ReturnType<typeof draftStore>
