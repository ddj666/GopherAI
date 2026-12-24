import { BrandMark } from '../../shared/ui/BrandMark'
import type { ReactNode } from 'react'

export function AccountLayout({ title, children }: { title: string; children: ReactNode }) {
  return (
    <main className="account-page">
      <section className="account-card" aria-labelledby="account-title">
        <BrandMark />
        <h1 id="account-title">{title}</h1>
        {children}
      </section>
    </main>
  )
}
