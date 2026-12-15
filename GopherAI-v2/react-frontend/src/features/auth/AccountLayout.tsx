import type { ReactNode } from 'react'

export function AccountLayout({ title, children }: { title: string; children: ReactNode }) {
  return (
    <main className="account-page">
      <section className="account-card" aria-labelledby="account-title">
        <h1 id="account-title">{title} GopherAI</h1>
        <p className="account-note">本机服务，账号密码只用于这台机器。</p>
        {children}
      </section>
    </main>
  )
}
