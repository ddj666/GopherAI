export function getToken() {
  return localStorage.getItem('token')
}

export function setToken(token: string) {
  localStorage.setItem('token', token)
}

export function clearToken() {
  window.dispatchEvent(new Event('gopherai:logout'))
  localStorage.removeItem('token')
}

let redirectingToLogin = false

export function handleUnauthorized(authorization: unknown) {
  const token = getToken()
  if (token && authorization !== `Bearer ${token}`) return

  clearToken()
  if (!redirectingToLogin && window.location.pathname !== '/login') {
    redirectingToLogin = true
    window.location.replace('/login?reason=expired')
  }
}
