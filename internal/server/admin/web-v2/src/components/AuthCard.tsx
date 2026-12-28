import type { ReactNode } from 'react'
import ThemeToggle from '@/components/ThemeToggle'

interface AuthCardProps {
  title: string
  description?: ReactNode
  children?: ReactNode
  footer?: ReactNode
}

/** Single-column page for the steps before someone has a team. */
export default function AuthCard({
  title,
  description,
  children,
  footer,
}: AuthCardProps) {
  return (
    <div className="flex min-h-screen flex-col bg-background">
      <header className="flex items-center justify-between px-4 py-4 sm:px-6">
        <a
          href="/"
          className="flex items-center gap-2.5 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <span className="flex size-7 items-center justify-center rounded-sm bg-[var(--portr-night-deep)]">
            <img
              src={`${import.meta.env.BASE_URL}portr-mark.svg`}
              alt=""
              className="size-5"
            />
          </span>
          <span className="text-sm font-semibold tracking-tight">Portr</span>
        </a>
        <ThemeToggle />
      </header>
      <main className="flex flex-1 items-center justify-center px-4 pt-6 pb-24">
        <div className="w-full max-w-sm">
          <h1 className="text-2xl font-semibold">{title}</h1>
          {description && (
            <p className="mt-2 text-sm text-muted-foreground">{description}</p>
          )}
          {children && <div className="mt-8">{children}</div>}
          {footer && (
            <p className="mt-6 text-sm text-muted-foreground">{footer}</p>
          )}
        </div>
      </main>
    </div>
  )
}
