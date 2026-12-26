// Run only on a fresh isolated Vite origin. Uses real browser transactions.
export async function verifyDraftUpgrade() {
  const lib = await import('/src/features/chat/drafts/database.ts')
  const { openDrafts, loadDrafts, saveDraft, forgetOwner, remember, settle } = lib
  const { account } = await import('/src/features/chat/drafts/quota.ts')
  const { read, transaction } = await import('/src/features/chat/drafts/schema.ts')
  const ok = (v, m) => {
    if (!v) throw Error(m)
  }
  ok(!(await indexedDB.databases()).some((d) => d.name === 'gopherai-chat'), 'use a fresh isolated test profile')
  const req = indexedDB.open('gopherai-chat', 1)
  req.onupgradeneeded = () => {
    for (const name of ['drafts', 'attachments', 'pendingRequests']) {
      let s = req.result.createObjectStore(name, { keyPath: ['owner', 'id'] })
      s.createIndex('owner', 'owner')
      s.createIndex('expires', 'expires')
    }
  }
  let old = await read(req),
    base = { owner: 'a', id: 'draft:1', updated: Date.now(), expires: Date.now() + 604800000 }
  const t = old.transaction([...old.objectStoreNames], 'readwrite')
  t.objectStore('drafts').put({ ...base, question: 'one', size: 7, revision: 'v1', image: true })
  t.objectStore('attachments').put({ ...base, file: new File(['test'], 'a.png', { type: 'image/png' }) })
  await read(
    t
      .objectStore('pendingRequests')
      .put({ ...base, id: 'one', requestId: 'one', sessionKey: base.id, executionId: 'ex' }),
  )
  let blocked = false
  const db = await openDrafts(() => {
    blocked = true
    old.close()
  })
  ok(blocked && db.version === 2, 'upgrade')
  const get = (name, id = base.id) => read(db.transaction(name).objectStore(name).get(['a', id]))
  ok(
    (await get('drafts')).question === 'one' &&
      (await get('attachments')).file.size === 4 &&
      (await get('pendingRequests', 'one')).executionId === 'ex',
    'retained',
  )
  const { maintain, loadPending } = lib
  const { loadImage } = await import('/src/features/chat/drafts/attachments.ts')
  const owner = 'a',
    key = base.id
  const usedBytes = () =>
    read(db.transaction('draftUsage').objectStore('draftUsage').get(owner)).then((r) => r?.bytes)
  const count = (name) => read(db.transaction(name).objectStore(name).count())
  await maintain(db, owner)
  ok((await usedBytes()) === 7, 'rebuild')
  const d = (await loadDrafts(db, owner)).drafts[key]
  const clock = Date.now
  const start = clock()
  Date.now = () => start + 86400000 * 6
  await saveDraft(db, owner, key, { ...d, question: 'renew', revision: 'v2' }, 'v1')
  Date.now = () => start + 86400000 * 8
  await maintain(db, owner)
  ok((await loadImage(db, owner, key, d.attachmentId)).image?.size === 4 && (await usedBytes()) === 9, 'renewed')
  ok((await loadPending(db, owner)).length === 0, 'pending expiry')
  Date.now = () => start + 86400000 * 14
  await maintain(db, owner)
  ok((await count('attachments')) === 0 && (await usedBytes()) === 0, 'expired')
  Date.now = clock
  const other = await openDrafts()
  const file = new File(['hello'], 'x.png')
  const img = { question: 'q', revision: '1', image: file, attachmentId: 'file' }
  await saveDraft(db, owner, key, img)
  const item = { requestId: 'rq', executionId: 'exec', sessionKey: key, draftRevision: '1' }
  ok(await remember(db, owner, item, '1'), 'remember')
  await saveDraft(
    other,
    owner,
    key,
    { ...img, revision: '2', image: new File(['1234567'], 'y.png'), attachmentId: 'next' },
    '1',
  )
  const x = await saveDraft(db, owner, key, { ...img, revision: '3' }, '1')
  await settle(db, owner, item, true, true)
  ok(x.conflict && (await usedBytes()) === 14 && (await get('drafts')).revision === '2', 'copy')
  await saveDraft(db, owner, key, { question: 'q', revision: '4' }, '2')
  ok((await usedBytes()) === 7 && (await count('attachments')) === 1, 'remove')
  await forgetOwner(db, owner)
  ok((await count('drafts')) === 0 && (await count('attachments')) === 0 && !(await usedBytes()), 'logout')
  const big = { ...img, image: new File([new Uint8Array(5 * 1024 * 1024)], 'q.png') }
  for (let i = 0; i < 4; i++) await saveDraft(db, owner, 'draft:' + i, big)
  const race = await Promise.allSettled([
    saveDraft(other, owner, 'draft:5', big),
    saveDraft(db, owner, 'draft:6', big),
  ])
  ok(
    race.filter((r) => r.status === 'fulfilled').length === 1 && (await usedBytes()) === 25 * 1024 * 1024 + 5,
    'quota race',
  )
  const before = await usedBytes()
  let failed = false
  try {
    await transaction(db, ['drafts', 'draftUsage'], 'readwrite', async (tx) => {
      await account(tx, owner, 0, 1)
      await read(tx.objectStore('drafts').put({ ...base, id: 'abort', size: 1 }))
      tx.abort()
    })
  } catch {
    failed = true
  }
  ok(failed && (await usedBytes()) === before && !(await get('drafts', 'abort')), 'rollback')
  await forgetOwner(db, owner)
  other.close()
  db.close()
}
