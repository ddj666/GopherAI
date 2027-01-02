export interface Availability {
  available: ReadonlySet<string>
  deleted: ReadonlySet<string>
}

export function watchLibrary(load: (signal: AbortSignal) => Promise<{ id: string }[]>,
  publish: (state: Availability) => void) {
  const known = new Set<string>()
  let pending: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let last = -Infinity
  let closed = false

  async function refresh() {
    if (closed) return
    clearTimeout(timer)
    timer = undefined
    pending?.abort()
    const request = new AbortController()
    pending = request
    // Only absence in a list requested after we learned the ID proves deletion.
    const checking = [...known]
    try {
      const rows = await load(request.signal)
      if (request.signal.aborted) return
      const available = new Set(rows.map(row => row.id))
      for (const id of available) known.add(id)
      last = Date.now()
      publish({ available, deleted: new Set(checking.filter(id => !available.has(id))) })
    } catch {
      // Retain the previous snapshot. A failed read cannot confirm a deletion.
      if (!request.signal.aborted) last = -Infinity
    } finally {
      if (pending === request) pending = undefined
    }
  }

  function schedule() {
    if (!closed && timer === undefined) timer = setTimeout(refresh, 80)
  }
  function ensure(id: string) {
    if (known.has(id)) return
    known.add(id)
    schedule()
  }
  function changed() {
    pending?.abort()
    schedule()
  }
  function activate() {
    if (!pending && Date.now() - last >= 10_000) schedule()
  }
  function dispose() {
    closed = true
    pending?.abort()
    clearTimeout(timer)
  }
  return { ensure, changed, activate, refresh, dispose }
}
