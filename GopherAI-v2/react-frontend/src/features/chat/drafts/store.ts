import { api, checkResult, type ApiResult } from '../../../shared/api/client'
import { scopeRecovery } from '../hooks/chatRecovery'
import { getToken } from '../../../shared/api/credentials'
import { canClearDraft, forgetOwner, hasContent, loadDrafts, openDrafts, remember, saveDraft, settle,
  type Draft, type Pending, type Delivery } from './database'

interface Snapshot {
  drafts: Record<string, Draft>
  ready: boolean
  notice?: string
}

export function draftStore() {
  const token = getToken()
  let state: Snapshot = { drafts: {}, ready: false }
  const listeners = new Set<() => void>()
  let db: IDBDatabase | undefined
  let owner = ''
  let closed = false
  const pending = new Map<string, Pending>()
  const aliases = new Map<string, string>()
  const versions = new Map<string, string>()
  const dirty = new Set<string>()
  let queue = Promise.resolve()
  let timer: number | undefined
  let deadline: number | undefined
  function publish(change: Partial<Snapshot>) {
    state = { ...state, ...change }
    for (const listener of listeners) listener()
  }
  function fallback() {
    publish({ notice: '无法保存本地草稿，本次编辑仅在当前页面保留。' })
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
      const draft = state.drafts[key]
      if (!draft) continue
      void enqueue(async database => {
        const target = aliases.get(key) ?? key
        const saved = await saveDraft(database, owner, target, draft, versions.get(target))
        if (!valid()) return
        if (saved.conflict) {
          if (saved.id === target) {
            publish({ notice: '其他标签页已修改原稿，本次清空只影响当前页面。' })
            return
          }
          aliases.set(key, saved.id)
          publish({ notice: '其他标签页已修改原稿。本页继续编辑独立副本，重新打开时可选择两份草稿。' })
        }
        if (hasContent(draft)) versions.set(saved.id, draft.revision)
        else versions.delete(saved.id)
      })
    }
    dirty.clear()
    return queue
  }
  function update(key: string, patch: Partial<Draft>) {
    if (!valid()) return
    const draft = { ...state.drafts[key], ...patch, revision: crypto.randomUUID() }
    draft.question ??= ''
    publish({ drafts: { ...state.drafts, [key]: draft } })
    dirty.add(key)
    clearTimeout(timer)
    if ('image' in patch || 'documentScope' in patch) void flush()
    else {
      timer = window.setTimeout(flush, 300)
      deadline ??= window.setTimeout(flush, 2000)
    }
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
      const opened = await openDrafts()
      if (signal.aborted || !valid()) { opened.close(); return }
      db = opened
      const dataSet = await loadDrafts(db, owner)
      if (signal.aborted || !valid()) return
      for (const request of dataSet.pending) {
        if (request.storageKey) request.sessionKey = request.storageKey
        pending.set(request.requestId, request)
      }
      for (const [key, draft] of Object.entries(dataSet.drafts)) versions.set(key, draft.revision)
      publish({ drafts: dataSet.drafts, ready: true })
      const recent = Object.keys(dataSet.drafts)[0]
      if (recent) restore(recent)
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
  function start(item: Pending) {
    void flush()
    pending.set(item.requestId, item)
    return enqueue(async database => {
      item.storageKey = aliases.get(item.sessionKey)
      await remember(database, owner, item)
    })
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
    void flush().then(() => db?.close())
  }
  return { init, pending, flush, start, finish, update, logout, dispose, valid,
    snapshot: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
  }
}
export type DraftStore = ReturnType<typeof draftStore>
