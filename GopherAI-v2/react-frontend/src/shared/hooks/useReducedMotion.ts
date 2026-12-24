import { useLayoutEffect, useMemo, useState, useSyncExternalStore } from 'react'

export function useMedia(query: string) {
  const media = useMemo(() => window.matchMedia(query), [query])
  return useSyncExternalStore(listener => {
    media.addEventListener('change', listener)
    return () => media.removeEventListener('change', listener)
  }, () => media.matches)
}

const key = 'gopherai:reduce-motion'
export function useReducedMotion() {
  const system = useMedia('(prefers-reduced-motion: reduce)')
  const [manual, setManual] = useState(() => {
    try { return localStorage.getItem(key) === '1' } catch { return false }
  })
  const reduced = system || manual
  useLayoutEffect(() => {
    const root = document.documentElement
    root.toggleAttribute('data-reduced', reduced)
    try { localStorage.setItem(key, manual ? '1' : '0') } catch { /* 仅在本页生效 */ }
    function visibility() { root.toggleAttribute('data-background', document.hidden) }
    visibility()
    document.addEventListener('visibilitychange', visibility)
    return () => {
      root.removeAttribute('data-reduced')
      root.removeAttribute('data-background')
      document.removeEventListener('visibilitychange', visibility)
    }
  }, [manual, reduced])
  return { reduced, system, toggle: () => setManual(!manual) }
}
