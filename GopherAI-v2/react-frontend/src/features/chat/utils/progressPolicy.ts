export function intervalMs(previous: number, changed: boolean, foreground: boolean) {
  return foreground ? (changed ? 1000 : Math.min(4000, Math.max(1000, previous * 2))) : 4000
}

export function acceptSnapshot(since: number, next: { revision: number; changed: boolean; statusOnly?: boolean }) {
  return !next.statusOnly && next.changed && next.revision > since
}
