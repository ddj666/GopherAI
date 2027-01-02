// React.lazy caches a rejected import. Keep the plain-text Suspense content
// visible while offline and give the shared chunk one retry on reconnect.
export async function loadAnswerPart<T>(load: () => Promise<T>, fallback: NoInfer<T>): Promise<T> {
  try {
    return await load()
  } catch {
    if (!navigator.onLine) {
      await new Promise<void>(resolve => window.addEventListener('online', () => resolve(), { once: true }))
    }
    return load().catch(() => fallback)
  }
}
