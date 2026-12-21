import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { login } from '../features/auth/api/login'
import { apiErrorMessage } from '../shared/api/client'
import { setToken } from '../shared/api/credentials'
import { AccountLayout } from '../features/auth/AccountLayout'

export function LoginPage() {
  const navigate = useNavigate()
  const [visible, setVisible] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState(() => new URLSearchParams(window.location.search).get('reason') === 'expired'
    ? '登录状态已过期，请重新登录。' : '')

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (submitting) return

    const values = new FormData(event.currentTarget)
    const username = String(values.get('username') ?? '')
    const password = String(values.get('password') ?? '')
    setError('')
    setSubmitting(true)

    try {
      setToken(await login(username, password))
      void navigate('/ai-chat', { replace: true, state: { signedIn: true } })
    } catch (failure) {
      setError(apiErrorMessage(failure, '登录失败，请重试'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <AccountLayout title="登录">
      <form className="account-form" onSubmit={handleSubmit}>
        <div className="form-field">
          <label className="account-label" htmlFor="login-username">账号</label>
          <input id="login-username" name="username" autoComplete="username" required placeholder="用户名" />
        </div>
        <div className="form-field">
          <label className="account-label" htmlFor="login-password">密码</label>
          <div className="password-field">
            <input type={visible ? 'text' : 'password'}
              id="login-password"
              name="password"
              autoComplete="current-password"
              minLength={6}
              required
            />
            <button type="button" aria-label={visible ? '隐藏密码' : '显示密码'} onClick={() => setVisible(!visible)}>
              {visible ? '隐藏' : '显示'}
            </button>
          </div>
        </div>
        <p className="form-error" role={error ? 'alert' : undefined} aria-live="polite">{error}</p>
        {/* 06 只允许一个循环动效（发送中移动段），登录中不用转圈。 */}
        <button type="submit" disabled={submitting}>
          {submitting ? '登录中…' : '登录'}
        </button>
      </form>
    </AccountLayout>
  )
}
