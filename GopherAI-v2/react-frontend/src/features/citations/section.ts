export function sectionKey(id: unknown) {
  if (typeof id === 'number') return Number.isSafeInteger(id) && id > 0 ? String(id) : undefined
  return typeof id === 'string' && /^[1-9][0-9]*$/.test(id) ? id : undefined
}

export function uniqueOffset(text: string, excerpt?: string) {
  if (!excerpt) return -1
  const at = text.indexOf(excerpt)
  return at >= 0 && at === text.lastIndexOf(excerpt) ? at : -1
}
